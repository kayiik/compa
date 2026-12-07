package gptlive

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/kayiik/compa/pkg/realtime"
)

func TestFixtureMapsEventsAndClientCommandsWithConfirmedFinalUsage(t *testing.T) {
	starts := make(chan map[string]any, 1)
	commands := make(chan map[string]any, 16)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(commands)
		if r.Header.Get("Authorization") != "Bearer fixture-key" {
			t.Error("authorization missing")
		}
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		var start map[string]any
		if conn.ReadJSON(&start) != nil {
			return
		}
		starts <- start
		_ = conn.WriteJSON(map[string]any{"type": "session.started", "session": map[string]string{"id": "fixture-session"}})
		for _, event := range []map[string]any{
			{"type": "session.input_transcript.delta", "delta": "Thursday", "start_ms": 100, "end_ms": 200},
			{"type": "session.output_transcript.delta", "delta": "Sure", "start_ms": 200, "end_ms": 300},
			{"type": "session.output_audio.delta", "delta": base64.StdEncoding.EncodeToString([]byte{0, 0, 1, 0})},
			{"type": "session.delegation.created", "offset_ms": 200, "delegation": map[string]string{"id": "d1", "target": "client"}},
			{"type": "session.usage.updated", "usage": map[string]float64{"seconds": 1.5}},
		} {
			_ = conn.WriteJSON(event)
		}
		for {
			var command map[string]any
			if conn.ReadJSON(&command) != nil {
				return
			}
			commands <- command
			switch command["type"] {
			case "session.input_audio.mute":
				_ = conn.WriteJSON(map[string]any{"type": "session.input_audio.muted", "client_event_id": command["event_id"]})
			case "session.input_audio.unmute":
				_ = conn.WriteJSON(map[string]any{"type": "session.input_audio.unmuted", "client_event_id": command["event_id"]})
			case "session.close":
				_ = conn.WriteJSON(map[string]any{"type": "session.closed", "reason": "close_requested", "usage": map[string]float64{"seconds": 2.5}})
				return
			}
		}
	}))
	defer server.Close()
	talker, err := New(Options{URL: "ws" + strings.TrimPrefix(server.URL, "http"), APIKey: "fixture-key"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	session, err := talker.Start(ctx, realtime.Config{Model: "gpt-live-1", Store: true, History: []realtime.Message{{Role: "user", Text: "past request"}, {Role: "assistant", Text: "past reply"}}})
	if err != nil {
		t.Fatal(err)
	}
	start := <-starts
	cfg := start["session"].(map[string]any)
	if cfg["store"] != false || cfg["delegation"].(map[string]any)["type"] != "client" || cfg["model"] != "gpt-live-1" {
		t.Fatalf("unsafe startup: %+v", cfg)
	}
	counts := make(map[string]int)
	for counts["usage"] == 0 {
		select {
		case event := <-session.Events():
			switch value := event.(type) {
			case realtime.Started:
				counts["started"]++
			case realtime.Transcript:
				counts[string(value.Speaker)]++
			case realtime.Audio:
				counts["audio"]++
			case realtime.Delegation:
				if value.ID != "d1" || value.Text != "" {
					t.Fatal("native delegation text was fabricated")
				}
				counts["delegation"]++
			case realtime.Usage:
				counts["usage"]++
			}
		case <-ctx.Done():
			t.Fatal("fixture events missing")
		}
	}
	for _, kind := range []string{"started", "owner", "assistant", "audio", "delegation", "usage"} {
		if counts[kind] != 1 {
			t.Fatalf("missing %s event", kind)
		}
	}
	if err := session.SendAudio([]byte{1, 0}); err != nil {
		t.Fatal(err)
	}
	if err := session.Commentary(ctx, "d1", "Result: ready"); err != nil {
		t.Fatal(err)
	}
	if err := session.Note(ctx, "d1", "Progress: checking"); err != nil {
		t.Fatal(err)
	}
	if err := session.Instruct(ctx, "Listen to the owner."); err != nil {
		t.Fatal(err)
	}
	if err := session.SetMuted(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := session.SetMuted(ctx, false); err != nil {
		t.Fatal(err)
	}
	closed, err := session.Close(ctx)
	if err != nil || closed.Usage.Seconds != 2.5 || closed.Reason != "close_requested" {
		t.Fatalf("close: %+v %v", closed, err)
	}
	seen := make(map[string]bool)
	for command := range commands {
		kind := command["type"].(string)
		seen[kind] = true
		if strings.HasSuffix(command["type"].(string), ".append") && command["type"] != "session.input_audio.append" {
			if _, ok := command["delegation_id"]; !ok {
				t.Fatal("append omitted required delegation_id")
			}
			if kind == "session.instructions.append" && command["delegation_id"] != nil || kind != "session.instructions.append" && command["delegation_id"] != "d1" {
				t.Fatal("append lost task/general-context correlation")
			}
		}
	}
	for _, kind := range []string{"session.input_audio.append", "session.commentary.append", "session.thinking.append", "session.instructions.append", "session.input_audio.mute", "session.input_audio.unmute", "session.close"} {
		if !seen[kind] {
			t.Fatalf("client command was mapped incorrectly: %s", kind)
		}
	}
}

func TestFixtureHTTP429RetriesOnceAndSanitizesErrors(t *testing.T) {
	var attempts, waits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		http.Error(w, "Bearer private-key", http.StatusTooManyRequests)
	}))
	defer server.Close()
	talker, err := New(Options{URL: "ws" + strings.TrimPrefix(server.URL, "http"), Wait: func(_ context.Context, delay time.Duration) error {
		if delay != 2*time.Second {
			t.Error("incorrect retry delay")
		}
		waits.Add(1)
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = talker.Start(context.Background(), realtime.Config{Model: "gpt-live-1"})
	var failure *realtime.Error
	if !errors.As(err, &failure) || failure.Code != "quota" || attempts.Load() != 2 || waits.Load() != 1 || strings.Contains(err.Error(), "private-key") {
		t.Fatalf("retry/error policy: %v attempts=%d", err, attempts.Load())
	}
}

func TestFixtureCloseReasonsAndUnconfirmedTransport(t *testing.T) {
	for _, reason := range []string{"close_requested", "expired", "content", "remote_hangup", "connection_lost", "no_terminal_event"} {
		t.Run(reason, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
				if err != nil {
					return
				}
				defer conn.Close()
				var request any
				_ = conn.ReadJSON(&request)
				_ = conn.WriteJSON(map[string]any{"type": "session.started", "session": map[string]string{"id": "s1"}})
				if reason != "no_terminal_event" {
					_ = conn.WriteJSON(map[string]any{"type": "session.closed", "reason": reason, "usage": map[string]float64{"seconds": 1}})
				}
			}))
			defer server.Close()
			talker, _ := New(Options{URL: "ws" + strings.TrimPrefix(server.URL, "http")})
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			session, err := talker.Start(ctx, realtime.Config{Model: "gpt-live-1"})
			if err != nil {
				t.Fatal(err)
			}
			for range session.Events() {
			}
			closed, err := session.Close(ctx)
			if (err == nil) != (reason != "no_terminal_event") || err == nil && closed.Reason != reason {
				t.Fatalf("confirmation: %+v %v", closed, err)
			}
		})
	}
}

func TestFixtureProviderErrorMapping(t *testing.T) {
	for code, want := range map[string]string{"invalid_api_key": "auth", "insufficient_quota": "quota", "connection_lost": "network", "invalid_request_error": "provider"} {
		if got := providerCode(code); got != want {
			t.Fatalf("%s -> %s", code, got)
		}
	}
	for _, raw := range []string{`{"type":"session.usage.updated","usage":{"seconds":-1}}`, `{"type":"session.output_audio.delta","delta":"invalid base64"}`, `{"type":"session.delegation.created","offset_ms":1,"delegation":{"id":"x","target":"responses"}}`, `{"type":"error","error":{"code":"invalid_api_key","message":"Bearer secret-private-key"}}`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			var start any
			_ = conn.ReadJSON(&start)
			_ = conn.WriteJSON(map[string]any{"type": "session.started", "session": map[string]string{"id": "s1"}})
			_ = conn.WriteJSON(json.RawMessage(raw))
		}))
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		talker, _ := New(Options{URL: "ws" + strings.TrimPrefix(server.URL, "http")})
		session, err := talker.Start(ctx, realtime.Config{Model: "gpt-live-1"})
		if err != nil {
			cancel()
			server.Close()
			t.Fatal(err)
		}
		var reported *realtime.Error
		for event := range session.Events() {
			if value, ok := event.(realtime.Error); ok {
				reported = &value
			}
		}
		_, err = session.Close(ctx)
		cancel()
		server.Close()
		want := "provider"
		if strings.Contains(raw, "invalid_api_key") {
			want = "auth"
		}
		if err == nil || reported == nil || reported.Code != want || !reported.Fatal || strings.Contains(reported.Message, "secret-private-key") {
			t.Fatalf("malformed/error fixture was not safely rejected: %+v %v", reported, err)
		}
	}
}

func TestLiveOptInStartAndClose(t *testing.T) {
	key := os.Getenv("COMPA_TEST_GPTLIVE_KEY")
	if key == "" || os.Getenv("COMPA_TEST_GPTLIVE_BUDGET_APPROVED") != "1" {
		t.Skip("requires explicit approved live budget and COMPA_TEST_GPTLIVE_KEY")
	}
	talker, err := New(Options{URL: "wss://api.openai.com/v1/live/sessions", APIKey: key})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	session, err := talker.Start(ctx, realtime.Config{Model: "gpt-live-1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := session.Close(ctx); err != nil {
		t.Fatal(err)
	}
}
