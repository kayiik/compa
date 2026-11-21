package gateway

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/kayiik/compa/pkg/agent"
	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/config"
	"github.com/kayiik/compa/pkg/voicecall"
)

func TestVoiceCallTargetRewritesEndpointsAndKeepsCredentialsServerSide(t *testing.T) {
	for endpoint, want := range map[string]string{"https://api.openai.com/v1": "wss://api.openai.com/v1/live/sessions", "https://proxy.example/openai/v1/": "wss://proxy.example/openai/v1/live/sessions", "http://127.0.0.1:1234/v1": "ws://127.0.0.1:1234/v1/live/sessions", "wss://proxy.example/v1/live/sessions": "wss://proxy.example/v1/live/sessions"} {
		got, err := callWebSocketURL(endpoint)
		if err != nil || got != want {
			t.Fatalf("endpoint %s: %s %v", endpoint, got, err)
		}
	}
	for _, endpoint := range []string{"https://user:secret@example/v1", "https://example/v1?key=secret", "file:///tmp/key", "https://example/v1#secret"} {
		if _, err := callWebSocketURL(endpoint); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("unsafe endpoint accepted or disclosed")
		}
	}
	cfg := config.DefaultConfig()
	cfg.Voice.Call.Target = "voice/gpt-live-1"
	instance := &config.ProviderInstanceConfig{ID: "voice", ProviderKind: "openai", State: config.ProviderInstanceStateEnabled, AuthConnectionRef: "credential:voice"}
	cfg.ProviderInstances = []*config.ProviderInstanceConfig{instance}
	reads := 0
	target, err := callTarget(cfg, func(ref string) (string, error) {
		reads++
		if ref != "credential:voice" {
			t.Error("wrong credential reference")
		}
		return "private-canary-key", nil
	})
	if err != nil || reads != 1 || target.Config.Model != "gpt-live-1" || target.Config.Store || target.Provider != "openai" {
		t.Fatalf("target resolution: %+v %v", target, err)
	}
	_, err = callTarget(cfg, func(string) (string, error) { return "", errors.New("private-canary-key credential failed") })
	if safe := voicecall.SafeError(err); safe.Code != "auth" || strings.Contains(safe.Message, "private-canary-key") {
		t.Fatal("credential failure leaked")
	}
	instance.State = config.ProviderInstanceStateDisabled
	reads = 0
	if _, err := callTarget(cfg, func(string) (string, error) { reads++; return "", nil }); err == nil || reads != 0 {
		t.Fatal("disabled instance read credentials or resolved")
	}
}

func TestVoiceCallGeminiTargetReusesPOCModelWithoutQueryCredentials(t *testing.T) {
	const path = "/ws/google.ai.generativelanguage.v1alpha.GenerativeService.BidiGenerateContent"
	for endpoint, want := range map[string]string{
		"https://generativelanguage.googleapis.com":               "wss://generativelanguage.googleapis.com" + path,
		"https://generativelanguage.googleapis.com/v1beta":        "wss://generativelanguage.googleapis.com" + path,
		"https://generativelanguage.googleapis.com/v1beta/openai": "wss://generativelanguage.googleapis.com" + path,
		"http://127.0.0.1:1234/proxy/v1beta":                      "ws://127.0.0.1:1234/proxy" + path,
	} {
		got, err := geminiCallWebSocketURL(endpoint)
		if err != nil || got != want {
			t.Fatalf("Gemini endpoint: %s %v", got, err)
		}
	}
	for _, endpoint := range []string{"https://user:private-key@google.example", "https://google.example?key=private-key"} {
		if _, err := geminiCallWebSocketURL(endpoint); err == nil || strings.Contains(err.Error(), "private-key") {
			t.Fatal("unsafe Gemini endpoint")
		}
	}
	cfg := config.DefaultConfig()
	cfg.Voice.Call = config.VoiceCallConfig{Target: "google/gemini-2.5-flash-native-audio-latest", Voice: "Puck"}
	cfg.ProviderInstances = []*config.ProviderInstanceConfig{{ID: "google", ProviderKind: "google", State: config.ProviderInstanceStateEnabled, AuthConnectionRef: "credential:gemini"}}
	target, err := callTarget(cfg, func(ref string) (string, error) {
		if ref != "credential:gemini" {
			t.Fatal("wrong reference")
		}
		return "private-fixture-key", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if caps := target.Talker.Capabilities(); caps.InputRate != 16000 || caps.OutputRate != 24000 || !caps.SignalsInterruption || target.Config.Model != "gemini-2.5-flash-native-audio-latest" {
		t.Fatalf("Gemini model/rates lost: %+v", caps)
	}
}

func TestVoiceCallGeminiDelegationRunsTheActualCompaReasonerAndCompletesItsFunction(t *testing.T) {
	t.Setenv(config.EnvHome, t.TempDir())
	finished := make(chan struct{}, 1)
	sawResult := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "fixture-key" || r.URL.RawQuery != "" {
			t.Error("Gemini gateway credential boundary lost")
		}
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		var request map[string]any
		if conn.ReadJSON(&request) != nil {
			return
		}
		_ = conn.WriteJSON(map[string]any{"setupComplete": map[string]any{}})
		_ = conn.WriteJSON(map[string]any{"toolCall": map[string]any{"functionCalls": []map[string]any{{"id": "gemini-request", "name": "delegate", "args": map[string]string{"request": "check the plan"}}}}})
		for conn.ReadJSON(&request) == nil {
			tool, ok := request["toolResponse"].(map[string]any)
			if !ok {
				continue
			}
			for _, item := range tool["functionResponses"].([]any) {
				response := item.(map[string]any)
				if response["id"] != "gemini-request" {
					t.Error("wrong Gemini function correlation")
				}
				if content, ok := response["response"].(map[string]any); ok && strings.Contains(content["content"].(string), "Gateway service result.") {
					sawResult = true
				}
				if response["willContinue"] == false {
					if !sawResult {
						t.Error("function completed before its real reasoner result")
					}
					finished <- struct{}{}
				}
			}
		}
	}))
	defer server.Close()
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Workspace = t.TempDir()
	cfg.Agents.Defaults.ModelName = "test-model"
	cfg.Voice.Call.Target = "google/gemini-2.5-flash-native-audio-latest"
	cfg.ProviderInstances = []*config.ProviderInstanceConfig{{ID: "google", ProviderKind: "google", Adapter: config.ProviderAdapterNative, Protocol: "google", State: config.ProviderInstanceStateEnabled, Endpoint: server.URL, AuthConnectionRef: "credential:fixture"}}
	messages := bus.NewMessageBus()
	defer messages.Close()
	al := agent.NewAgentLoop(cfg, messages, serviceCallReasoner{})
	defer al.Close()
	service, err := newCallService(al, messages, func() (*config.Config, error) { return cfg, nil }, func(_ context.Context, cfg *config.Config) (voicecall.TalkerTarget, error) {
		return callTarget(cfg, func(string) (string, error) { return "fixture-key", nil })
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- al.Run(ctx) }()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("reasoner did not exit")
		}
	}()
	stream, err := service.Open(ctx, voicecall.Start{SessionID: "gemini", Owner: bus.InboundContext{Channel: "web", ChatID: "web:gemini", ChatType: "direct", SenderID: "web-user", SenderIsOwner: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = stream.Close("owner")
		select {
		case <-stream.Done():
		case <-ctx.Done():
			t.Error("Gemini service did not exit")
		}
	}()
	for {
		select {
		case <-finished:
			return
		case <-stream.Events():
		case <-ctx.Done():
			t.Fatal("Gemini-to-Compa delegated result did not complete")
		}
	}
}
