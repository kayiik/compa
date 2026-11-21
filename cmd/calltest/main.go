// calltest is a development-only WAV driver for the gateway's call protocol.
package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/kayiik/compa/pkg/realtime"
	"github.com/kayiik/compa/pkg/realtime/pcm"
)

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(parent context.Context, args []string, stdout io.Writer) (runErr error) {
	flags := flag.NewFlagSet("calltest", flag.ContinueOnError)
	address := flags.String("url", "", "gateway ws(s)://.../web/call?session_id=... (required)")
	tokenFile := flags.String("token-file", "", "channel-token file; otherwise COMPA_CALLTEST_TOKEN")
	outDir := flags.String("out", "", "private output directory for events.jsonl and assistant.wav (required)")
	timeout := flags.Duration("timeout", 2*time.Minute, "maximum driver duration")
	settle := flags.Duration("settle", 2*time.Second, "silence after each WAV")
	var paths []string
	flags.Func("wav", "owner PCM16 mono WAV, repeated in playback order", func(value string) error { paths = append(paths, value); return nil })
	if err := flags.Parse(args); err != nil {
		return err
	}
	u, err := url.Parse(*address)
	if err != nil || u.Host == "" || u.Scheme != "ws" && u.Scheme != "wss" || u.User != nil || u.Query().Has("token") || u.Query().Get("session_id") == "" || len(paths) == 0 || *outDir == "" || *timeout <= 0 || *settle < 0 {
		return errors.New("calltest: provide a credential-free call URL, WAV inputs and -out; durations must be bounded")
	}
	token := strings.TrimSpace(os.Getenv("COMPA_CALLTEST_TOKEN"))
	if *tokenFile != "" {
		data, err := os.ReadFile(*tokenFile)
		if err != nil {
			return errors.New("calltest: cannot read token file")
		}
		token = strings.TrimSpace(string(data))
	}
	if token == "" {
		return errors.New("calltest: channel token is required")
	}
	var recordings [][]byte
	for _, path := range paths {
		data, err := readWAV(path)
		if err != nil {
			return fmt.Errorf("calltest: invalid input WAV: %w", err)
		}
		recordings = append(recordings, data)
	}
	if err := os.MkdirAll(*outDir, 0o700); err != nil {
		return err
	}
	events, err := os.OpenFile(filepath.Join(*outDir, "events.jsonl"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer events.Close()
	audio, err := os.OpenFile(filepath.Join(*outDir, "assistant.wav"), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer audio.Close()
	if _, err := audio.Write(make([]byte, 44)); err != nil {
		return err
	}
	audioBytes := 0
	defer func() {
		_, err := audio.Seek(0, io.SeekStart)
		if err == nil {
			_, err = audio.Write(wavHeader(audioBytes))
		}
		if runErr == nil {
			runErr = err
		}
	}()
	ctx, cancel := context.WithTimeout(parent, *timeout)
	defer cancel()
	conn, _, err := (&websocket.Dialer{HandshakeTimeout: 10 * time.Second}).DialContext(ctx, u.String(), http.Header{"Authorization": {"Bearer " + token}})
	if err != nil {
		return errors.New("calltest: gateway connection failed")
	}
	defer conn.Close()
	stopClose := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopClose()
	conn.SetReadLimit(256 << 10)
	if err := conn.WriteJSON(map[string]string{"type": "call.start"}); err != nil {
		return err
	}
	started := time.Now()
	encoder := json.NewEncoder(events)
	frames := make(chan driverFrame, 16)
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		defer close(frames)
		for {
			kind, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			select {
			case frames <- driverFrame{kind, data, time.Since(started)}:
			case <-ctx.Done():
				return
			}
		}
	}()
	defer func() { cancel(); _ = conn.Close(); <-readDone }()
	marks := make(chan timing, 16)
	sent := make(chan error, 1)
	senderDone := make(chan struct{})
	sending := false
	defer func() {
		cancel()
		_ = conn.Close()
		if sending {
			<-senderDone
		}
	}()
	firstAudio := false
	resultAudio := false
	fmt.Fprintln(stdout, "elapsed_ms\tevent")
	for {
		select {
		case <-ctx.Done():
			return errors.New("calltest: deadline reached before confirmed call end")
		case mark := <-marks:
			if err := encoder.Encode(mark); err != nil {
				return err
			}
			fmt.Fprintf(stdout, "%d\t%s\n", mark.ElapsedMS, mark.Event)
		case err := <-sent:
			if err != nil {
				return errors.New("calltest: audio sender failed")
			}
		case frame, ok := <-frames:
			if !ok {
				return errors.New("calltest: connection closed before call.ended")
			}
			if frame.kind == websocket.BinaryMessage {
				if audioBytes+len(frame.data) > int((*timeout/time.Second)+1)*48000 {
					return errors.New("calltest: output audio exceeds driver duration")
				}
				if _, err := audio.Write(frame.data); err != nil {
					return err
				}
				audioBytes += len(frame.data)
				if !firstAudio {
					firstAudio = true
					mark := timing{"first_assistant_audio", frame.elapsed.Milliseconds()}
					if err := encoder.Encode(mark); err != nil {
						return err
					}
					fmt.Fprintf(stdout, "%d\t%s\n", mark.ElapsedMS, mark.Event)
				}
				if resultAudio {
					resultAudio = false
					if err := encoder.Encode(timing{"first_result_audio", frame.elapsed.Milliseconds()}); err != nil {
						return err
					}
				}
				continue
			}
			var event map[string]any
			if json.Unmarshal(frame.data, &event) != nil {
				return errors.New("calltest: invalid gateway JSON")
			}
			event["received_ms"] = frame.elapsed.Milliseconds()
			if err := encoder.Encode(event); err != nil {
				return err
			}
			kind, _ := event["type"].(string)
			fmt.Fprintf(stdout, "%d\t%s\n", frame.elapsed.Milliseconds(), kind)
			if kind == "call.started" && !sending {
				sending = true
				go func() {
					defer close(senderDone)
					sent <- sendRecordings(ctx, conn, recordings, *settle, started, marks)
				}()
			}
			if kind == "call.task" {
				if payload, ok := event["payload"].(map[string]any); ok && payload["status"] == "done" {
					resultAudio = true
					if err := encoder.Encode(timing{"turn_end", frame.elapsed.Milliseconds()}); err != nil {
						return err
					}
				}
			}
			if kind == "call.ended" {
				cancel()
				_ = conn.Close()
				if sending {
					<-senderDone
				}
				draining := true
				for draining {
					select {
					case mark := <-marks:
						if err := encoder.Encode(mark); err != nil {
							return err
						}
						fmt.Fprintf(stdout, "%d\t%s\n", mark.ElapsedMS, mark.Event)
					default:
						draining = false
					}
				}
				payload, _ := event["payload"].(map[string]any)
				if payload["confirmed"] != true {
					return errors.New("calltest: provider finalization was unconfirmed")
				}
				return nil
			}
		}
	}
}

type driverFrame struct {
	kind    int
	data    []byte
	elapsed time.Duration
}
type timing struct {
	Event     string `json:"event"`
	ElapsedMS int64  `json:"elapsed_ms"`
}

func sendRecordings(ctx context.Context, conn *websocket.Conn, recordings [][]byte, settle time.Duration, started time.Time, marks chan<- timing) error {
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	send := func(data []byte) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
		if err := conn.SetWriteDeadline(time.Now().Add(2 * time.Second)); err != nil {
			return err
		}
		return conn.WriteMessage(websocket.BinaryMessage, data)
	}
	for i, recording := range recordings {
		for len(recording) > 0 {
			size := min(960, len(recording))
			frame := make([]byte, 960)
			copy(frame, recording[:size])
			recording = recording[size:]
			if err := send(frame); err != nil {
				return err
			}
		}
		select {
		case marks <- timing{fmt.Sprintf("request_%d_audio_end", i+1), time.Since(started).Milliseconds()}:
		case <-ctx.Done():
			return ctx.Err()
		}
		for silence := time.Duration(0); silence < settle; silence += 20 * time.Millisecond {
			if err := send(make([]byte, 960)); err != nil {
				return err
			}
		}
	}
	return conn.WriteJSON(map[string]string{"type": "call.end"})
}

func readWAV(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 32<<20))
	if err != nil {
		return nil, err
	}
	if len(data) < 44 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return nil, errors.New("expected RIFF/WAVE")
	}
	var rate realtime.Rate
	var audio []byte
	for offset := 12; offset+8 <= len(data); {
		kind := string(data[offset : offset+4])
		size := int(binary.LittleEndian.Uint32(data[offset+4:]))
		offset += 8
		if size > len(data)-offset {
			return nil, errors.New("truncated WAV chunk")
		}
		if kind == "fmt " {
			if size < 16 || binary.LittleEndian.Uint16(data[offset:]) != 1 || binary.LittleEndian.Uint16(data[offset+2:]) != 1 || binary.LittleEndian.Uint16(data[offset+14:]) != 16 {
				return nil, errors.New("expected mono PCM16 WAV")
			}
			rate = realtime.Rate(binary.LittleEndian.Uint32(data[offset+4:]))
		}
		if kind == "data" {
			audio = data[offset : offset+size]
		}
		offset += size + size%2
	}
	if len(audio) == 0 || len(audio)%2 != 0 {
		return nil, errors.New("empty or truncated WAV audio")
	}
	resampler, err := pcm.New(rate, realtime.Rate24k)
	if err != nil {
		return nil, err
	}
	converted, err := resampler.Push(audio)
	if err != nil {
		return nil, err
	}
	tail, err := resampler.Flush()
	return append(converted, tail...), err
}

func wavHeader(size int) []byte {
	header := make([]byte, 44)
	copy(header, "RIFF")
	copy(header[8:], "WAVEfmt ")
	copy(header[36:], "data")
	binary.LittleEndian.PutUint32(header[4:], uint32(size+36))
	binary.LittleEndian.PutUint32(header[16:], 16)
	binary.LittleEndian.PutUint16(header[20:], 1)
	binary.LittleEndian.PutUint16(header[22:], 1)
	binary.LittleEndian.PutUint32(header[24:], 24000)
	binary.LittleEndian.PutUint32(header[28:], 48000)
	binary.LittleEndian.PutUint16(header[32:], 2)
	binary.LittleEndian.PutUint16(header[34:], 16)
	binary.LittleEndian.PutUint32(header[40:], uint32(size))
	return header
}
