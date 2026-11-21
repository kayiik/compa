// Package gptlive implements GPT-Live primary WebSockets with client delegation.
// Provider messages/endpoints/credentials never appear in normalized errors.
package gptlive

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gorilla/websocket"
	"github.com/kayiik/compa/pkg/realtime"
)

type Options struct {
	URL, APIKey string
	Headers     http.Header
	Dialer      *websocket.Dialer
	Wait        func(context.Context, time.Duration) error
}
type Talker struct{ options Options }

func New(options Options) (*Talker, error) {
	u, err := url.Parse(options.URL)
	if err != nil || u.Host == "" || u.Scheme != "ws" && u.Scheme != "wss" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, failure("provider")
	}
	options.Headers = options.Headers.Clone()
	if options.Wait == nil {
		options.Wait = func(ctx context.Context, delay time.Duration) error {
			timer := time.NewTimer(delay)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-timer.C:
				return nil
			}
		}
	}
	return &Talker{options}, nil
}

func (*Talker) Capabilities() realtime.Capabilities {
	return realtime.Capabilities{InputRate: 24000, OutputRate: 24000, Delegation: realtime.DelegationNative, MaxAppendTokens: 500}
}

func (t *Talker) Start(parent context.Context, cfg realtime.Config) (realtime.Session, error) {
	if cfg.Validate() != nil {
		return nil, failure("provider")
	}
	budget := 0
	for _, message := range cfg.History {
		budget += len(message.Text) + 12
	}
	if len(cfg.History) > 128 || budget > 8192 || len(cfg.Instructions) > 16384 {
		return nil, failure("provider")
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	dialer := *websocket.DefaultDialer
	if t.options.Dialer != nil {
		dialer = *t.options.Dialer
	}
	dialer.HandshakeTimeout = 10 * time.Second
	headers := t.options.Headers.Clone()
	if headers == nil {
		headers = make(http.Header)
	}
	if t.options.APIKey != "" {
		headers.Set("Authorization", "Bearer "+t.options.APIKey)
	}
	var conn *websocket.Conn
	for attempt := 0; attempt < 2; attempt++ {
		var response *http.Response
		var err error
		conn, response, err = dialer.DialContext(ctx, t.options.URL, headers)
		if err == nil {
			break
		}
		status := 0
		if response != nil {
			status = response.StatusCode
			_ = response.Body.Close()
		}
		if status == http.StatusTooManyRequests && attempt == 0 {
			if t.options.Wait(ctx, 2*time.Second) != nil {
				return nil, failure("network")
			}
			continue
		}
		return nil, failure(statusCode(status))
	}
	if conn == nil {
		return nil, failure("network")
	}
	stopHandshake := context.AfterFunc(ctx, func() { _ = conn.Close() })
	ready := false
	defer func() {
		stopHandshake()
		if !ready {
			_ = conn.Close()
		}
	}()
	conn.SetReadLimit(512 << 10)
	deadline, _ := ctx.Deadline()
	_ = conn.SetWriteDeadline(deadline)
	_ = conn.SetReadDeadline(deadline)
	input := make([]map[string]any, 0, len(cfg.History))
	for _, message := range cfg.History {
		kind := "input_text"
		if message.Role == "assistant" {
			kind = "output_text"
		}
		input = append(input, map[string]any{"type": "message", "role": message.Role, "content": []map[string]string{{"type": kind, "text": message.Text}}})
	}
	audio := map[string]any{"format": map[string]any{"type": "audio/pcm", "rate": 24000}}
	if cfg.Voice != "" {
		audio["output"] = map[string]string{"voice": cfg.Voice}
	}
	start := map[string]any{"type": "session.start", "event_id": "start-" + rand.Text(), "session": map[string]any{"model": cfg.Model, "instructions": cfg.Instructions, "input": input, "audio": audio, "delegation": map[string]string{"type": "client"}, "store": false}}
	if conn.WriteJSON(start) != nil {
		return nil, failure("network")
	}
	_, data, err := conn.ReadMessage()
	if err != nil {
		return nil, failure("network")
	}
	var event wireEvent
	if json.Unmarshal(data, &event) != nil {
		return nil, failure("provider")
	}
	if event.Type == "error" {
		return nil, failure(providerCode(event.Error.Code))
	}
	if event.Type != "session.started" || event.Session.ID == "" || event.Session.Store || event.Session.Delegation.Type != "" && event.Session.Delegation.Type != "client" {
		return nil, failure("provider")
	}
	if parent.Err() != nil || ctx.Err() != nil {
		return nil, failure("network")
	}
	stopHandshake()
	_ = conn.SetReadDeadline(time.Time{})
	s := &Session{id: event.Session.ID, conn: conn, ctx: parent, events: make(chan realtime.Event, 65), done: make(chan struct{}), known: make(map[string]struct{}), acks: make(map[string]pendingMute)}
	s.events <- realtime.Started{SessionID: s.id}
	s.stopParent = context.AfterFunc(parent, func() { _ = conn.Close() })
	ready = true
	go s.read()
	return s, nil
}

type wireEvent struct {
	Type          string          `json:"type"`
	ClientEventID string          `json:"client_event_id"`
	Delta         string          `json:"delta"`
	Start         int64           `json:"start_ms"`
	End           int64           `json:"end_ms"`
	Offset        int64           `json:"offset_ms"`
	Reason        string          `json:"reason"`
	Usage         *realtime.Usage `json:"usage"`
	Session       struct {
		ID         string `json:"id"`
		Store      bool   `json:"store"`
		Delegation struct {
			Type string `json:"type"`
		} `json:"delegation"`
	} `json:"session"`
	Delegation struct {
		ID     string `json:"id"`
		Target string `json:"target"`
	} `json:"delegation"`
	Error struct {
		Code string `json:"code"`
	} `json:"error"`
}

type pendingMute struct {
	muted bool
	done  chan struct{}
}

type Session struct {
	id         string
	conn       *websocket.Conn
	ctx        context.Context
	stopParent func() bool
	writeMu    sync.Mutex
	mu         sync.Mutex
	events     chan realtime.Event
	done       chan struct{}
	closed     bool
	closing    bool
	final      realtime.Closed
	err        error
	usage      float64
	known      map[string]struct{}
	acks       map[string]pendingMute
}

func (s *Session) ID() string                    { return s.id }
func (s *Session) Events() <-chan realtime.Event { return s.events }

func (s *Session) write(ctx context.Context, value any, allowClosing bool) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	s.mu.Lock()
	closed := s.closed || s.closing && !allowClosing
	s.mu.Unlock()
	if closed {
		return realtime.ErrClosed
	}
	deadline := time.Now().Add(5 * time.Second)
	if parent, ok := ctx.Deadline(); ok && parent.Before(deadline) {
		deadline = parent
	}
	_ = s.conn.SetWriteDeadline(deadline)
	if s.conn.WriteJSON(value) != nil {
		_ = s.conn.Close()
		return failure("network")
	}
	return nil
}

func (s *Session) SendAudio(audio []byte) error {
	if len(audio)%2 != 0 || len(audio) > 192000 {
		return realtime.ErrInvalidPCM
	}
	return s.write(s.ctx, map[string]string{"type": "session.input_audio.append", "audio": base64.StdEncoding.EncodeToString(audio)}, false)
}
func (s *Session) append(ctx context.Context, kind, id, text string) error {
	if text == "" || !utf8.ValidString(text) || len(text) > 500 {
		return failure("provider")
	}
	var delegation any
	if id != "" {
		s.mu.Lock()
		_, known := s.known[id]
		s.mu.Unlock()
		if !known {
			return failure("provider")
		}
		delegation = id
	}
	return s.write(ctx, map[string]any{"type": kind, "event_id": "append-" + rand.Text(), "delegation_id": delegation, "content": text}, false)
}
func (s *Session) Commentary(ctx context.Context, id, text string) error {
	return s.append(ctx, "session.commentary.append", id, text)
}
func (s *Session) Note(ctx context.Context, id, text string) error {
	return s.append(ctx, "session.thinking.append", id, text)
}
func (s *Session) Instruct(ctx context.Context, text string) error {
	return s.append(ctx, "session.instructions.append", "", text)
}

func (s *Session) SetMuted(ctx context.Context, muted bool) error {
	id := "mute-" + rand.Text()
	ack := make(chan struct{})
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return realtime.ErrClosed
	}
	if len(s.acks) >= 64 {
		s.mu.Unlock()
		return realtime.ErrBackpressure
	}
	s.acks[id] = pendingMute{muted: muted, done: ack}
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.acks, id); s.mu.Unlock() }()
	kind := "session.input_audio.unmute"
	if muted {
		kind = "session.input_audio.mute"
	}
	if err := s.write(ctx, map[string]string{"type": kind, "event_id": id}, false); err != nil {
		return err
	}
	select {
	case <-ack:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-s.done:
		return realtime.ErrClosed
	}
}

func (s *Session) Close(ctx context.Context) (realtime.Closed, error) {
	s.mu.Lock()
	closing, closed := s.closing, s.closed
	s.closing = true
	s.mu.Unlock()
	if !closing && !closed {
		if err := s.write(ctx, map[string]string{"type": "session.close", "event_id": "close-" + rand.Text()}, true); err != nil {
			_ = s.conn.Close()
		}
	}
	select {
	case <-s.done:
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.final, s.err
	case <-ctx.Done():
		_ = s.conn.Close()
		return realtime.Closed{}, ctx.Err()
	}
}

func (s *Session) read() {
	var final realtime.Closed
	var endErr error
	defer func() {
		_ = s.conn.Close()
		s.stopParent()
		s.mu.Lock()
		defer s.mu.Unlock()
		if final.Usage.Seconds < s.usage {
			final.Usage.Seconds = s.usage
		}
		s.final, s.err, s.closed = final, endErr, true
		if endErr == nil {
			s.events <- final
		} else {
			select {
			case s.events <- *failure(providerCodeFromError(endErr)):
			default:
			}
		}
		close(s.events)
		close(s.done)
	}()
	for {
		kind, data, err := s.conn.ReadMessage()
		if err != nil {
			endErr = failure("network")
			return
		}
		var wire wireEvent
		if kind != websocket.TextMessage || json.Unmarshal(data, &wire) != nil {
			endErr = failure("provider")
			return
		}
		var event realtime.Event
		switch wire.Type {
		case "session.input_transcript.delta", "session.output_transcript.delta":
			speaker := realtime.SpeakerUser
			if wire.Type == "session.output_transcript.delta" {
				speaker = realtime.SpeakerAssistant
			}
			if wire.Start < 0 || wire.End < wire.Start || len(wire.Delta) > 8192 {
				endErr = failure("provider")
				return
			}
			event = realtime.Transcript{Speaker: speaker, Text: wire.Delta, StartMs: wire.Start, EndMs: wire.End}
		case "session.output_audio.delta":
			audio, err := base64.StdEncoding.DecodeString(wire.Delta)
			if err != nil || len(audio)%2 != 0 || len(audio) > 192000 {
				endErr = failure("provider")
				return
			}
			event = realtime.Audio{PCM: audio}
		case "session.delegation.created":
			if wire.Delegation.Target != "client" || wire.Delegation.ID == "" || len(wire.Delegation.ID) > 200 || wire.Offset < 0 {
				endErr = failure("provider")
				return
			}
			s.mu.Lock()
			limit := len(s.known) >= 4096
			if !limit {
				s.known[wire.Delegation.ID] = struct{}{}
			}
			s.mu.Unlock()
			if limit {
				endErr = realtime.ErrBackpressure
				return
			}
			event = realtime.Delegation{ID: wire.Delegation.ID, OffsetMs: wire.Offset}
		case "session.usage.updated":
			if !validUsage(wire.Usage) {
				endErr = failure("provider")
				return
			}
			s.mu.Lock()
			s.usage = max(s.usage, wire.Usage.Seconds)
			s.mu.Unlock()
			event = *wire.Usage
		case "session.input_audio.muted", "session.input_audio.unmuted":
			s.mu.Lock()
			if ack, ok := s.acks[wire.ClientEventID]; ok {
				if ack.muted != (wire.Type == "session.input_audio.muted") {
					s.mu.Unlock()
					endErr = failure("provider")
					return
				}
				close(ack.done)
				delete(s.acks, wire.ClientEventID)
			}
			s.mu.Unlock()
			continue
		case "session.thinking.appended", "session.commentary.appended", "session.instructions.appended", "session.updated":
			continue
		case "session.closed":
			if !validUsage(wire.Usage) {
				endErr = failure("provider")
				return
			}
			reason := "provider"
			switch wire.Reason {
			case "close_requested", "expired", "content", "remote_hangup", "connection_lost":
				reason = wire.Reason
			}
			final = realtime.Closed{Reason: reason, Usage: *wire.Usage}
			return
		case "error":
			endErr = failure(providerCode(wire.Error.Code))
			return
		default:
			continue // additive provider notifications are not delegated work
		}
		if len(s.events) >= 64 {
			endErr = realtime.ErrBackpressure
			return
		}
		s.events <- event
	}
}

func validUsage(usage *realtime.Usage) bool {
	return usage != nil && usage.Seconds >= 0 && !math.IsNaN(usage.Seconds) && !math.IsInf(usage.Seconds, 0)
}
func statusCode(status int) string {
	switch status {
	case 401, 403:
		return "auth"
	case 429:
		return "quota"
	case 0, 408, 502, 503, 504:
		return "network"
	default:
		return "provider"
	}
}
func providerCode(code string) string {
	switch strings.ToLower(code) {
	case "invalid_api_key", "authentication_error", "unauthorized", "auth":
		return "auth"
	case "insufficient_quota", "rate_limit_exceeded", "quota":
		return "quota"
	case "connection_lost", "network":
		return "network"
	default:
		return "provider"
	}
}
func providerCodeFromError(err error) string {
	var value *realtime.Error
	if errors.As(err, &value) {
		return value.Code
	}
	return "provider"
}
func failure(code string) *realtime.Error {
	return &realtime.Error{Code: code, Message: "The live voice provider could not complete the request.", Fatal: true}
}

var _ realtime.Talker = (*Talker)(nil)
var _ realtime.Session = (*Session)(nil)
