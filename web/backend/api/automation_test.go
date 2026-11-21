package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/kayiik/compa/pkg/automation"
	"github.com/kayiik/compa/pkg/config"
	ppid "github.com/kayiik/compa/pkg/pid"
)

func TestStrictBearerToken(t *testing.T) {
	cases := []struct {
		header string
		want   string
	}{
		{header: "Bearer compa_at_token", want: "compa_at_token"},
		{header: "bearer compa_at_token"},
		{header: "Bearer "},
		{header: "Bearer \tcompa_at_token"},
		{header: "Bearer compa_at_token "},
		{header: "Bearer first second"},
		{header: "Basic compa_at_token"},
	}
	for _, tc := range cases {
		if got := strictBearerToken(tc.header); got != tc.want {
			t.Errorf("strictBearerToken(%q) = %q, want %q", tc.header, got, tc.want)
		}
	}
}

func setupAutomationGateway(t *testing.T, serverURL string) (*Handler, *http.ServeMux, automation.Token, string) {
	t.Helper()
	t.Setenv(config.EnvHome, t.TempDir())

	originalMatcher := gatewayProcessMatcher
	gatewayProcessMatcher = func(int) (bool, bool) { return true, true }
	gateway.mu.Lock()
	originalPID := gateway.pidData
	originalWebToken := gateway.webChatToken
	gateway.pidData = nil
	gateway.mu.Unlock()
	t.Cleanup(func() {
		gatewayProcessMatcher = originalMatcher
		gateway.mu.Lock()
		gateway.pidData = originalPID
		gateway.webChatToken = originalWebToken
		gateway.mu.Unlock()
		ppid.RemovePidFile(globalConfigDir())
	})

	configPath := filepath.Join(t.TempDir(), "config.json")
	cfg := config.DefaultConfig()
	cfg.Gateway.Host = "127.0.0.1"
	cfg.Gateway.Port = mustGatewayTestPort(t, serverURL)
	if err := config.SaveConfig(configPath, cfg); err != nil {
		t.Fatalf("SaveConfig() error = %v", err)
	}
	pidData := ppid.PidFileData{
		PID:   os.Getpid(),
		Token: "gateway-control-token",
		Host:  cfg.Gateway.Host,
		Port:  cfg.Gateway.Port,
	}
	writeTestPidFile(t, pidData)

	store := automation.NewStore(config.GetHome())
	token, rawToken, err := store.Create("nightly report")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	h := NewHandler(configPath)
	mux := http.NewServeMux()
	h.registerAutomationRoutes(mux)
	return h, mux, token, rawToken
}

func automationRequest(t *testing.T, method, path, token string, body string) *http.Request {
	t.Helper()
	request := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	return request
}

func TestAutomationTurnRoutesAuthenticateAndProxyTokenContext(t *testing.T) {
	var forwarded []struct {
		method  string
		tokenID string
		request automation.TurnRequest
	}
	var ownerToken automation.Token
	kernel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != automation.GatewayTurnsPath && r.URL.Path != automation.GatewayTurnsPath+"/turn_public" {
			t.Errorf("gateway path = %q", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer gateway-control-token" {
			t.Errorf("gateway authorization = %q", got)
		}
		call := struct {
			method  string
			tokenID string
			request automation.TurnRequest
		}{method: r.Method, tokenID: r.Header.Get("X-Compa-Automation-Token-ID")}
		if r.Method == http.MethodPost {
			if err := json.NewDecoder(r.Body).Decode(&call.request); err != nil {
				t.Errorf("decode forwarded request: %v", err)
			}
		}
		forwarded = append(forwarded, call)
		if call.tokenID != ownerToken.ID {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodPost {
			_ = json.NewEncoder(w).Encode(automation.TurnStatus{TurnID: call.request.ID, Status: automation.StatusQueued})
			return
		}
		_ = json.NewEncoder(w).Encode(automation.TurnStatus{TurnID: "turn_public", Status: automation.StatusCompleted, Reply: "ready"})
	}))
	defer kernel.Close()

	h, mux, token, rawToken := setupAutomationGateway(t, kernel.URL)
	ownerToken = token
	bad := httptest.NewRecorder()
	mux.ServeHTTP(bad, automationRequest(t, http.MethodPost, "/api/agent/turns", rawToken,
		`{"session":"reports","message":"hello","unexpected":true}`))
	if bad.Code != http.StatusBadRequest || len(forwarded) != 0 {
		t.Fatalf("unknown field response = %d, forwarded = %d", bad.Code, len(forwarded))
	}

	created := httptest.NewRecorder()
	mux.ServeHTTP(created, automationRequest(t, http.MethodPost, "/api/agent/turns", rawToken,
		`{"session":"reports","message":"hello"}`))
	if created.Code != http.StatusAccepted {
		t.Fatalf("submit status = %d, body = %s", created.Code, created.Body.String())
	}
	if created.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("submit cache control = %q", created.Header().Get("Cache-Control"))
	}
	var submitted automation.TurnStatus
	if err := json.Unmarshal(created.Body.Bytes(), &submitted); err != nil {
		t.Fatalf("decode submit = %v", err)
	}
	if submitted.TurnID == "" || submitted.Status != automation.StatusQueued {
		t.Fatalf("submit status = %#v", submitted)
	}
	if len(forwarded) != 1 || forwarded[0].tokenID != token.ID || forwarded[0].request.TokenID != token.ID || forwarded[0].request.WaitSeconds != 0 {
		t.Fatalf("forwarded request = %#v", forwarded)
	}

	status := httptest.NewRecorder()
	mux.ServeHTTP(status, automationRequest(t, http.MethodGet, "/api/agent/turns/turn_public", rawToken, ""))
	if status.Code != http.StatusOK || !bytes.Contains(status.Body.Bytes(), []byte(`"reply":"ready"`)) {
		t.Fatalf("poll status = %d, body = %s", status.Code, status.Body.String())
	}

	_, otherRaw, err := h.automationStore().Create("other")
	if err != nil {
		t.Fatalf("Create(other) error = %v", err)
	}
	other := httptest.NewRecorder()
	mux.ServeHTTP(other, automationRequest(t, http.MethodGet, "/api/agent/turns/turn_public", otherRaw, ""))
	if other.Code != http.StatusNotFound || bytes.Contains(other.Body.Bytes(), []byte("ready")) {
		t.Fatalf("other token poll = %d, body = %s", other.Code, other.Body.String())
	}

	if err := h.automationStore().Revoke(token.ID); err != nil {
		t.Fatalf("Revoke() error = %v", err)
	}
	revoked := httptest.NewRecorder()
	mux.ServeHTTP(revoked, automationRequest(t, http.MethodPost, "/api/agent/turns", rawToken,
		`{"session":"reports","message":"hello"}`))
	if revoked.Code != http.StatusUnauthorized {
		t.Fatalf("revoked submit = %d, body = %s", revoked.Code, revoked.Body.String())
	}
}

func TestAutomationTurnWaitsAtLauncherForGatewayStatus(t *testing.T) {
	polls := 0
	kernel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var req automation.TurnRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode submit: %v", err)
			}
			_ = json.NewEncoder(w).Encode(automation.TurnStatus{TurnID: req.ID, Status: automation.StatusQueued})
			return
		}
		polls++
		_ = json.NewEncoder(w).Encode(automation.TurnStatus{TurnID: "turn_wait", Status: automation.StatusCompleted, Reply: "finished"})
	}))
	defer kernel.Close()

	_, mux, _, rawToken := setupAutomationGateway(t, kernel.URL)
	result := httptest.NewRecorder()
	mux.ServeHTTP(result, automationRequest(t, http.MethodPost, "/api/agent/turns", rawToken,
		`{"session":"reports","message":"hello","wait_seconds":1}`))
	if result.Code != http.StatusOK || !bytes.Contains(result.Body.Bytes(), []byte(`"status":"completed"`)) || polls == 0 {
		t.Fatalf("wait response = %d, polls = %d, body = %s", result.Code, polls, result.Body.String())
	}
}

func TestAutomationTokenManagementDoesNotCacheRawSecrets(t *testing.T) {
	t.Setenv(config.EnvHome, t.TempDir())
	h := NewHandler(filepath.Join(t.TempDir(), "config.json"))
	mux := http.NewServeMux()
	h.registerAutomationRoutes(mux)

	created := httptest.NewRecorder()
	mux.ServeHTTP(created, automationRequest(t, http.MethodPost, "/api/agent/automation/tokens", "", `{"name":"nightly"}`))
	if created.Code != http.StatusCreated || created.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("create token = %d, cache = %q", created.Code, created.Header().Get("Cache-Control"))
	}
	var response struct {
		Token   string           `json:"token"`
		Details automation.Token `json:"details"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode create = %v", err)
	}
	if response.Token == "" || response.Details.ID == "" {
		t.Fatalf("create response = %#v", response)
	}

	listed := httptest.NewRecorder()
	mux.ServeHTTP(listed, automationRequest(t, http.MethodGet, "/api/agent/automation/tokens", "", ""))
	if listed.Code != http.StatusOK || bytes.Contains(listed.Body.Bytes(), []byte(response.Token)) {
		t.Fatalf("list response = %d, body = %s", listed.Code, listed.Body.String())
	}

	revoked := httptest.NewRecorder()
	mux.ServeHTTP(revoked, automationRequest(t, http.MethodDelete, "/api/agent/automation/tokens/"+response.Details.ID, "", ""))
	if revoked.Code != http.StatusOK {
		t.Fatalf("revoke response = %d, body = %s", revoked.Code, revoked.Body.String())
	}
}
