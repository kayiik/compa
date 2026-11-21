package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kayiik/compa/pkg/config"
	ppid "github.com/kayiik/compa/pkg/pid"
)

func TestCallProxyAndProbeUseTheGatewayWithoutLeakingCredentials(t *testing.T) {
	t.Setenv(config.EnvHome, t.TempDir())
	originalMatcher := gatewayProcessMatcher
	gatewayProcessMatcher = func(int) (bool, bool) { return true, true }
	oldPID, oldToken := gateway.pidData, gateway.webChatToken
	t.Cleanup(func() {
		gatewayProcessMatcher = originalMatcher
		gateway.pidData = oldPID
		gateway.webChatToken = oldToken
		ppid.RemovePidFile(globalConfigDir())
	})
	code := ""
	kernel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("Origin") != "" {
			t.Error("browser credentials reached the kernel")
		}
		switch r.URL.Path {
		case "/web/call":
			if r.URL.Query().Get("session_id") != "s1" || r.Header.Get(protocolKey) != "token.gateway-token" {
				t.Error("call proxy lost session/token")
			}
			_, _ = w.Write([]byte("call-proxied"))
		case "/web/call/test":
			if r.Header.Get("Authorization") != "Bearer gateway-token" {
				t.Error("probe did not use the private gateway token")
			}
			if code == "" {
				_, _ = w.Write([]byte(`{"ok":true}`))
				return
			}
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"ok":false,"code":"` + code + `","message":"Bearer private-provider-key https://private.example"}`))
		default:
			t.Error("unexpected gateway path")
			http.NotFound(w, r)
		}
	}))
	defer kernel.Close()
	cfg := config.DefaultConfig()
	cfg.Gateway.Host, cfg.Gateway.Port = "127.0.0.1", mustGatewayTestPort(t, kernel.URL)
	configPath := filepath.Join(t.TempDir(), "config.json")
	if err := config.SaveConfig(configPath, cfg); err != nil {
		t.Fatal(err)
	}
	writeTestPidFile(t, ppid.PidFileData{PID: os.Getpid(), Token: "gateway-control", Host: cfg.Gateway.Host, Port: cfg.Gateway.Port})
	gateway.pidData = &ppid.PidFileData{PID: os.Getpid(), Host: cfg.Gateway.Host, Port: cfg.Gateway.Port}
	gateway.webChatToken = "gateway-token"
	h := NewHandler(configPath)
	mux := http.NewServeMux()
	h.registerWebChatRoutes(mux)
	h.registerVoiceRoutes(mux)
	request := newWebChatProxyRequest(http.MethodGet, "/web/call?session_id=s1")
	request.Header.Set("Cookie", "dashboard=private-cookie")
	request.Header.Set("Authorization", "Bearer dashboard-private")
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || recorder.Body.String() != "call-proxied" {
		t.Fatalf("call proxy: %d %s", recorder.Code, recorder.Body.String())
	}
	foreign := newWebChatProxyRequest(http.MethodGet, "/web/call?session_id=s1")
	foreign.Header.Set("Origin", "https://foreign.example")
	recorder = httptest.NewRecorder()
	mux.ServeHTTP(recorder, foreign)
	if recorder.Code != http.StatusForbidden {
		t.Fatal("call proxy accepted another browser origin")
	}
	for _, value := range []string{"", "auth", "quota", "network", "provider"} {
		code = value
		recorder = httptest.NewRecorder()
		mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/voice/call/test", nil))
		if code == "" && recorder.Code != http.StatusOK || code != "" && recorder.Code != http.StatusBadGateway {
			t.Fatalf("probe %s: %d %s", code, recorder.Code, recorder.Body.String())
		}
		if strings.Contains(recorder.Body.String(), "private-provider-key") || strings.Contains(recorder.Body.String(), "private.example") {
			t.Fatal("probe exposed provider error details")
		}
		if code != "" && !strings.Contains(recorder.Body.String(), `"code":"`+code+`"`) {
			t.Fatalf("probe lost normalized error code: %s", recorder.Body.String())
		}
	}
}
