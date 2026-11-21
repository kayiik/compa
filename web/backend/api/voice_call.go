package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/kayiik/compa/pkg/config"
	"github.com/kayiik/compa/pkg/voicecall"
)

// A call test goes through the running gateway's same provider resolver. The
// launcher forwards only its private channel token, never browser credentials,
// and returns normalized codes/messages rather than upstream error bodies.
func (h *Handler) handleTestVoiceCall(w http.ResponseWriter, r *http.Request) {
	fail := func(code string, status int) {
		end := voicecall.StartFailure(config.VoiceCallConfig{}, code)
		writeJSON(w, status, map[string]any{"ok": false, "code": end.ErrorCode, "message": end.Message})
	}
	if !h.gatewayAvailableForProxy() {
		fail("network", http.StatusServiceUnavailable)
		return
	}
	gateway.mu.Lock()
	token := gateway.webChatToken
	gateway.mu.Unlock()
	if token == "" {
		fail("not_configured", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	url := *h.gatewayProxyURL()
	url.Path, url.RawQuery = "/web/call/test", ""
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, url.String(), nil)
	if err != nil {
		fail("network", http.StatusBadGateway)
		return
	}
	request.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		fail("network", http.StatusBadGateway)
		return
	}
	defer response.Body.Close()
	var result struct {
		OK   bool   `json:"ok"`
		Code string `json:"code"`
	}
	if json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&result) != nil {
		fail("network", http.StatusBadGateway)
		return
	}
	if response.StatusCode == http.StatusOK && result.OK {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	code := result.Code
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		code = "auth"
	}
	if response.StatusCode == http.StatusTooManyRequests {
		code = "quota"
	}
	fail(code, http.StatusBadGateway)
}
