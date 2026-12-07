package web

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/config"
	"github.com/kayiik/compa/pkg/media"
	"github.com/kayiik/compa/pkg/session/history"
)

func testVoiceWAV() []byte {
	wav := make([]byte, 44+320)
	copy(wav, "RIFF")
	binary.LittleEndian.PutUint32(wav[4:], uint32(len(wav)-8))
	copy(wav[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(wav[16:], 16)
	binary.LittleEndian.PutUint16(wav[20:], 1)
	binary.LittleEndian.PutUint16(wav[22:], 1)
	binary.LittleEndian.PutUint32(wav[24:], 16_000)
	binary.LittleEndian.PutUint32(wav[28:], 32_000)
	binary.LittleEndian.PutUint16(wav[32:], 2)
	binary.LittleEndian.PutUint16(wav[34:], 16)
	copy(wav[36:], "data")
	binary.LittleEndian.PutUint32(wav[40:], 320)
	return wav
}

func voiceChannel(t *testing.T, dir string) (*WebChannel, *bus.MessageBus) {
	t.Helper()
	msgBus := bus.NewMessageBus()
	cfg := &config.WebChatSettings{}
	cfg.SetToken("test-token")
	ch, err := NewWebChannel(&config.Channel{Type: config.ChannelWeb, Enabled: true}, cfg, msgBus)
	if err != nil {
		t.Fatal(err)
	}
	ch.SetSessionHistory(func() history.Reader { return history.Reader{Dir: dir} })
	ch.SetMediaStore(media.NewFileMediaStore())
	if err := ch.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ch.Stop(context.Background()) })
	return ch, msgBus
}

func TestWebVoiceMessageIsArchivedAndPublishedForGatewayTranscription(t *testing.T) {
	dir := t.TempDir()
	ch, msgBus := voiceChannel(t, dir)
	ch.SetName("my-web-chat")
	wav := testVoiceWAV()
	ch.handleMessageSend(&webConn{id: "conn-1", sessionID: "sess-1"}, WebMessage{
		Type: TypeMessageSend, ID: "client-1", Payload: map[string]any{
			"voice": "data:audio/wav;base64," + base64.StdEncoding.EncodeToString(wav),
		},
	})
	var inbound bus.InboundMessage
	select {
	case inbound = <-msgBus.InboundChan():
	case <-time.After(time.Second):
		t.Fatal("voice message was not published")
	}
	if inbound.Content != "[voice]" || len(inbound.Media) != 1 || inbound.MessageID != "client-1" || !inbound.Context.SenderIsOwner {
		t.Fatalf("inbound voice = %+v", inbound)
	}
	if inbound.Context.Channel != "my-web-chat" {
		t.Fatalf("web channel alias was not preserved: %+v", inbound.Context)
	}
	path, meta, err := ch.GetMediaStore().ResolveWithMeta(inbound.Media[0])
	if err != nil || meta.ContentType != "audio/wav" || meta.CleanupPolicy != media.CleanupPolicyForgetOnly {
		t.Fatalf("transcriber media = %+v, %v", meta, err)
	}
	if err := ch.GetMediaStore().ReleaseAll(inbound.MediaScope); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("turn cleanup deleted voice message: %v", err)
	}
	// A fresh channel has no transient media refs. Its authenticated route
	// must still play the archived recording, including HTTP range requests.
	restarted, _ := voiceChannel(t, dir)
	url := inbound.Context.Raw[bus.MetadataKeyVoiceURL]
	for _, authenticated := range []bool{false, true} {
		req := httptest.NewRequest("GET", url, nil)
		if authenticated {
			req.Header.Set("Authorization", "Bearer test-token")
			req.Header.Set("Range", "bytes=0-43")
		}
		rec := httptest.NewRecorder()
		restarted.ServeHTTP(rec, req)
		if !authenticated {
			if rec.Code != 401 {
				t.Fatalf("unauthenticated audio status = %d", rec.Code)
			}
			continue
		}
		if rec.Code != 206 || !bytes.Equal(rec.Body.Bytes(), wav[:44]) || rec.Header().Get("Content-Type") != "audio/wav" ||
			rec.Header().Get("Content-Security-Policy") != MediaContentSecurityPolicy {
			t.Fatalf("audio after restart: status=%d headers=%v body=%q", rec.Code, rec.Header(), rec.Body.Bytes())
		}
	}
}

func TestWebVoiceRejectsInvalidUploadsWithoutPublishing(t *testing.T) {
	ch, msgBus := voiceChannel(t, t.TempDir())
	conn, received, cleanup := newTestWebSocket(t)
	defer cleanup()
	pc := &webConn{id: "conn-1", conn: conn, sessionID: "sess-1"}
	for _, raw := range []any{nil, 123, "https://example.com/audio.wav", "data:audio/ogg;base64,T2dnUw==",
		"data:audio/wav;base64,invalid!", "data:audio/wav;base64," + base64.StdEncoding.EncodeToString([]byte("not WAV"))} {
		ch.handleMessageSend(pc, WebMessage{Type: TypeMessageSend, ID: "client-1", Payload: map[string]any{"voice": raw}})
		got := mustReceiveWebMessage(t, received)
		if got.Type != TypeError || got.Payload["code"] != "invalid_voice" || got.Payload[PayloadKeyRequestID] != "client-1" {
			t.Fatalf("invalid upload response = %+v", got)
		}
		select {
		case msg := <-msgBus.InboundChan():
			t.Fatalf("invalid audio reached the agent: %+v", msg)
		default:
		}
	}
}

func TestWebVoiceTranscriptUpdatesTheOriginalRecording(t *testing.T) {
	ch, _ := voiceChannel(t, t.TempDir())
	conn, received, cleanup := newTestWebSocket(t)
	defer cleanup()
	ch.addConnForTest(&webConn{id: "conn-1", conn: conn, sessionID: "sess-1"})
	recording, _, err := ch.receiveVoice("sess-1", "client-1", "data:audio/wav;base64,"+base64.StdEncoding.EncodeToString(testVoiceWAV()))
	if err != nil {
		t.Fatal(err)
	}
	for _, failure := range []string{"", "no_speech", "failed"} {
		text := "hello from the recording"
		if failure != "" {
			text = ""
		}
		err := ch.VoiceTranscribed(context.Background(), "web:sess-1", bus.VoiceTranscript{
			RecordingID: recording.ID, MessageID: "client-1", Text: text, Error: failure,
		})
		if err != nil {
			t.Fatal(err)
		}
		frame := mustReceiveWebMessage(t, received)
		if frame.Type != TypeMessageTranscript || frame.SessionID != "sess-1" || frame.Payload["message_id"] != "client-1" || frame.Payload["url"] != recording.URL() {
			t.Fatalf("transcript frame = %+v", frame)
		}
		if failure == "" && frame.Payload["text"] != text || failure != "" && frame.Payload[PayloadKeyError] != failure {
			t.Fatalf("transcript outcome = %+v", frame)
		}
		archive, _ := ch.voiceStore()
		stored, err := archive.Load(recording.ID)
		if err != nil || stored.Transcript != text || stored.Error != failure {
			t.Fatalf("durable transcript = %+v, %v", stored, err)
		}
	}
	if err := ch.VoiceTranscribed(context.Background(), "web:sess-1", bus.VoiceTranscript{
		RecordingID: recording.ID, MessageID: "another-message", Text: "wrong bubble",
	}); err == nil {
		t.Fatal("transcript could be attached to a different message")
	}
	assertNoWebMessage(t, received)
}

func TestHandsFreeTranscriptCannotActAsASlashCommand(t *testing.T) {
	ch, msgBus := voiceChannel(t, t.TempDir())
	ch.handleMessageSend(&webConn{id: "conn-1", sessionID: "s1"}, WebMessage{
		Type: TypeMessageSend, ID: "voice-text-1", Payload: map[string]any{"content": "/approve abc123", "voice_text": true},
	})
	select {
	case inbound := <-msgBus.InboundChan():
		if inbound.Content != "[voice: /approve abc123]" || inbound.Context.Raw[bus.MetadataKeyVoiceTranscript] != "/approve abc123" {
			t.Fatalf("voice text was not separated from commands: %+v", inbound)
		}
	case <-time.After(time.Second):
		t.Fatal("voice text was not published")
	}
}

func TestTemporaryChatMetadataIsPublishedOnTheInboundTurn(t *testing.T) {
	ch, msgBus := voiceChannel(t, t.TempDir())
	ch.handleMessageSend(&webConn{id: "conn-1", sessionID: "s1"}, WebMessage{
		Type:    TypeMessageSend,
		ID:      "temporary-1",
		Payload: map[string]any{"content": "one-off question", "temporary": true},
	})
	select {
	case inbound := <-msgBus.InboundChan():
		if inbound.Context.Raw[bus.MetadataKeyTemporaryChat] != "true" {
			t.Fatalf("temporary chat metadata = %q, want true", inbound.Context.Raw[bus.MetadataKeyTemporaryChat])
		}
	case <-time.After(time.Second):
		t.Fatal("temporary chat message was not published")
	}
}
