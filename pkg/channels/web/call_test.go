package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/config"
	"github.com/kayiik/compa/pkg/realtime"
	"github.com/kayiik/compa/pkg/realtime/fake"
	"github.com/kayiik/compa/pkg/session"
	"github.com/kayiik/compa/pkg/voicecall"
)

type callTestFeed struct{}

func (callTestFeed) Close() error  { return nil }
func (callTestFeed) Healthy() bool { return true }

func callServer(t *testing.T) (*httptest.Server, *fake.Talker) {
	t.Helper()
	t.Setenv(config.EnvHome, t.TempDir())
	ch := newTestWebChannel(t)
	ch.SetRunning(true)
	ctx, cancel := context.WithCancel(context.Background())
	ch.ctx = ctx
	cfg := config.DefaultConfig()
	cfg.Voice.Call.Target = "test/gpt-live-1"
	talker := fake.New()
	service, err := voicecall.NewService(voicecall.ServiceOptions{
		Config: func() (*config.Config, error) { return cfg, nil },
		Resolve: func(owner bus.InboundContext) (voicecall.SessionSeed, error) {
			return voicecall.SessionSeed{SessionKey: session.BuildOpaqueSessionKey(owner.ChatID)}, nil
		},
		Target: func(context.Context, *config.Config) (voicecall.TalkerTarget, error) {
			return voicecall.TalkerTarget{Talker: talker, Config: realtime.Config{Model: "test-model"}, Provider: "fake", Model: "test-model"}, nil
		},
		Publish: func(context.Context, bus.InboundMessage) error { return nil },
		Subscribe: func(context.Context, string, func(voicecall.ReasonerEvent) error) (voicecall.RuntimeFeed, error) {
			return callTestFeed{}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ch.SetCallService(service)
	server := httptest.NewServer(ch)
	t.Cleanup(func() { cancel(); _ = ch.Stop(context.Background()); server.Close() })
	return server, talker
}

func TestCallSocketRequiresTokenOriginAndOneConnectionPerSession(t *testing.T) {
	server, talker := callServer(t)
	url := "ws" + strings.TrimPrefix(server.URL, "http") + "/web/call?session_id=s1"
	for _, tc := range []struct {
		headers http.Header
		status  int
	}{
		{nil, http.StatusUnauthorized},
		{http.Header{"Authorization": {"Bearer wrong"}}, http.StatusUnauthorized},
		{http.Header{"Authorization": {"Bearer test-token"}, "Origin": {"https://foreign.example"}}, http.StatusForbidden},
	} {
		conn, response, err := websocket.DefaultDialer.Dial(url, tc.headers)
		if conn != nil {
			_ = conn.Close()
		}
		if err == nil || response == nil || response.StatusCode != tc.status {
			t.Fatalf("socket gate: response=%v error=%v", response, err)
		}
		_ = response.Body.Close()
	}
	headers := http.Header{"Authorization": {"Bearer test-token"}}
	first, _, err := websocket.DefaultDialer.Dial(url, headers)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, response, err := websocket.DefaultDialer.Dial(url, headers)
	if second != nil {
		_ = second.Close()
	}
	if err == nil || response == nil || response.StatusCode != http.StatusConflict {
		t.Fatalf("second call: %v %v", response, err)
	}
	_ = response.Body.Close()
	if len(talker.Sessions()) != 0 {
		t.Fatal("provider session opened before call.start")
	}
}

func TestCallSocketRelaysPCMFlushCaptionsAndConfirmedEnd(t *testing.T) {
	server, talker := callServer(t)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/web/call?session_id=s1", http.Header{"Authorization": {"Bearer test-token"}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if err := conn.WriteJSON(map[string]any{"type": "call.start", "payload": map[string]string{"language": "pt-BR"}}); err != nil {
		t.Fatal(err)
	}
	readType := func(want string) map[string]any {
		t.Helper()
		for {
			kind, data, err := conn.ReadMessage()
			if err != nil {
				t.Fatal(err)
			}
			if kind == websocket.BinaryMessage {
				if len(data) > 960 {
					t.Fatal("output was not paced in 20ms frames")
				}
				continue
			}
			var frame struct {
				Type    string         `json:"type"`
				Payload map[string]any `json:"payload"`
			}
			if err := json.Unmarshal(data, &frame); err != nil {
				t.Fatal(err)
			}
			if frame.Type == want {
				return frame.Payload
			}
		}
	}
	started := readType("call.started")
	if started["session_id"] != "s1" || started["provider"] != "fake" {
		t.Fatalf("started frame: %+v", started)
	}
	provider := talker.Sessions()[0]
	if provider.Config().Store || provider.Config().Language != "pt-BR" {
		t.Fatal("call lost privacy/language settings")
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, make([]byte, 960)); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for _, event := range []realtime.Event{realtime.Transcript{Speaker: realtime.SpeakerUser, Text: "hello", StartMs: 0, EndMs: 100}, realtime.Audio{PCM: make([]byte, 48000)}, realtime.Interrupted{}} {
		if err := provider.Emit(ctx, event); err != nil {
			t.Fatal(err)
		}
	}
	if caption := readType("call.caption"); caption["text"] != "hello" {
		t.Fatalf("caption: %+v", caption)
	}
	readType("call.flush")
	if err := conn.WriteJSON(map[string]string{"type": "call.end"}); err != nil {
		t.Fatal(err)
	}
	ended := readType("call.ended")
	if ended["reason"] != "owner" || ended["confirmed"] != true {
		t.Fatalf("end: %+v", ended)
	}
}

func TestCallProbeAuthenticatesAndClosesItsFakeSession(t *testing.T) {
	server, talker := callServer(t)
	for _, token := range []string{"", "Bearer test-token"} {
		request, err := http.NewRequest(http.MethodPost, server.URL+"/web/call/test", nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Authorization", token)
		response, err := server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if token == "" && response.StatusCode != http.StatusUnauthorized || token != "" && response.StatusCode != http.StatusOK {
			t.Fatalf("probe auth status: %d", response.StatusCode)
		}
	}
	if sessions := talker.Sessions(); len(sessions) != 1 {
		t.Fatal("probe did not start exactly one session")
	} else if err := sessions[0].SendAudio(make([]byte, 960)); err != realtime.ErrClosed {
		t.Fatal("probe left the provider session open")
	}
}
