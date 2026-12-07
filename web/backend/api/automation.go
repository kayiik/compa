package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"github.com/kayiik/compa/pkg/automation"
	"github.com/kayiik/compa/pkg/config"
)

const (
	automationRequestsPerSecond = 1
	automationRequestBurst      = 5
	automationGatewayBodyLimit  = 128 << 10
	automationRequestBodyLimit  = 1 << 20
	automationPollInterval      = 250 * time.Millisecond
)

var automationGatewayHTTPClient = &http.Client{
	Transport: &http.Transport{
		Proxy:                 nil,
		MaxIdleConns:          16,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       30 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
	},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (h *Handler) registerAutomationRoutes(mux *http.ServeMux) {
	// These management routes stay behind dashboard authentication. Only the
	// two /api/agent/turns routes are machine endpoints.
	mux.HandleFunc("GET /api/agent/automation/tokens", h.handleAutomationTokensList)
	mux.HandleFunc("POST /api/agent/automation/tokens", h.handleAutomationTokenCreate)
	mux.HandleFunc("DELETE /api/agent/automation/tokens/{id}", h.handleAutomationTokenRevoke)

	mux.HandleFunc("POST /api/agent/turns", h.handleAutomationTurn)
	mux.HandleFunc("GET /api/agent/turns/{id}", h.handleAutomationTurnStatus)
}

func (h *Handler) automationStore() *automation.Store {
	return automation.NewStore(config.GetHome())
}

func (h *Handler) handleAutomationTokensList(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	tokens, err := h.automationStore().List()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "could not load automation tokens")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": tokens})
}

func (h *Handler) handleAutomationTokenCreate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req struct {
		Name string `json:"name"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	token, rawToken, err := h.automationStore().Create(req.Name)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	// The raw token is intentionally only in this creation response. The
	// store keeps the SHA-256 hash and list responses omit it entirely.
	writeJSON(w, http.StatusCreated, map[string]any{"token": rawToken, "details": token})
}

func (h *Handler) handleAutomationTokenRevoke(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	err := h.automationStore().Revoke(r.PathValue("id"))
	switch {
	case errors.Is(err, automation.ErrNotFound):
		writeJSONError(w, http.StatusNotFound, "automation token not found")
	case err != nil:
		writeJSONError(w, http.StatusInternalServerError, "could not revoke automation token")
	default:
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

type publicAutomationTurnRequest struct {
	Session     string `json:"session"`
	Message     string `json:"message"`
	WaitSeconds int    `json:"wait_seconds,omitempty"`
}

func (h *Handler) handleAutomationTurn(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	token, ok := h.authenticateAutomationRequest(w, r)
	if !ok {
		return
	}
	var input publicAutomationTurnRequest
	if err := decodeAutomationTurnBody(w, r, &input); err != nil {
		status := http.StatusBadRequest
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			status = http.StatusRequestEntityTooLarge
		}
		writeJSONError(w, status, err.Error())
		return
	}
	req, err := automation.ValidateTurnRequest(automation.TurnRequest{
		ID:          automation.NewTurnID(),
		TokenID:     token.ID,
		TokenName:   token.Name,
		Session:     input.Session,
		Message:     input.Message,
		WaitSeconds: input.WaitSeconds,
	})
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !h.gatewayAvailableForProxy() {
		writeJSONError(w, http.StatusServiceUnavailable, "gateway is not running")
		return
	}
	// The gateway responds immediately. The launcher owns an optional long
	// wait, avoiding the gateway server's 30-second write deadline.
	req.WaitSeconds = 0
	status, _, err := h.forwardAutomationTurn(r.Context(), http.MethodPost, automation.GatewayTurnsPath, req, token.ID)
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, "gateway automation service is unavailable")
		return
	}
	if input.WaitSeconds > 0 {
		status, ready, err := h.waitForAutomationTurn(r.Context(), token.ID, req.ID, input.WaitSeconds, status)
		if err != nil {
			writeJSONError(w, http.StatusBadGateway, "gateway automation service is unavailable")
			return
		}
		if ready {
			writeJSON(w, http.StatusOK, status)
			return
		}
		writeJSON(w, http.StatusAccepted, status)
		return
	}
	writeJSON(w, http.StatusAccepted, status)
}

func (h *Handler) handleAutomationTurnStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	token, ok := h.authenticateAutomationRequest(w, r)
	if !ok {
		return
	}
	turnID := strings.TrimSpace(r.PathValue("id"))
	if turnID == "" || strings.Contains(turnID, "/") {
		writeJSONError(w, http.StatusNotFound, "turn not found")
		return
	}
	if !h.gatewayAvailableForProxy() {
		writeJSONError(w, http.StatusServiceUnavailable, "gateway is not running")
		return
	}
	status, code, err := h.forwardAutomationTurn(
		r.Context(),
		http.MethodGet,
		automation.GatewayTurnsPath+"/"+turnID,
		automation.TurnRequest{},
		token.ID,
	)
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, "gateway automation service is unavailable")
		return
	}
	if code == http.StatusNotFound {
		writeJSONError(w, http.StatusNotFound, "turn not found")
		return
	}
	writeJSON(w, code, status)
}

func (h *Handler) authenticateAutomationRequest(w http.ResponseWriter, r *http.Request) (automation.Token, bool) {
	rawToken := strictBearerToken(r.Header.Get("Authorization"))
	if rawToken == "" {
		writeJSONError(w, http.StatusUnauthorized, "invalid automation token")
		return automation.Token{}, false
	}
	token, err := h.automationStore().Authenticate(rawToken)
	if errors.Is(err, automation.ErrInvalidToken) {
		writeJSONError(w, http.StatusUnauthorized, "invalid automation token")
		return automation.Token{}, false
	}
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "could not validate automation token")
		return automation.Token{}, false
	}
	if !h.allowAutomationRequest(token.ID) {
		w.Header().Set("Retry-After", "1")
		writeJSONError(w, http.StatusTooManyRequests, "automation token rate limit exceeded")
		return automation.Token{}, false
	}
	return token, true
}

func (h *Handler) allowAutomationRequest(tokenID string) bool {
	h.automationMu.Lock()
	defer h.automationMu.Unlock()
	limiter := h.automationLimiters[tokenID]
	if limiter == nil {
		limiter = rate.NewLimiter(rate.Limit(automationRequestsPerSecond), automationRequestBurst)
		h.automationLimiters[tokenID] = limiter
	}
	return limiter.Allow()
}

func strictBearerToken(header string) string {
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return ""
	}
	token := strings.TrimPrefix(header, prefix)
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return ""
	}
	return token
}

func decodeAutomationTurnBody(w http.ResponseWriter, r *http.Request, target any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, automationRequestBodyLimit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("request body must contain one JSON object")
	}
	return nil
}

func (h *Handler) waitForAutomationTurn(
	ctx context.Context,
	tokenID, turnID string,
	waitSeconds int,
	initial automation.TurnStatus,
) (automation.TurnStatus, bool, error) {
	status := initial
	deadline := time.NewTimer(time.Duration(waitSeconds) * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(automationPollInterval)
	defer ticker.Stop()
	for {
		if automation.IsTerminal(status.Status) || status.Status == automation.StatusWaitingApproval || status.Status == automation.StatusWaitingInput {
			return status, true, nil
		}
		select {
		case <-ctx.Done():
			return status, false, ctx.Err()
		case <-deadline.C:
			return status, false, nil
		case <-ticker.C:
			var code int
			var err error
			status, code, err = h.forwardAutomationTurn(
				ctx,
				http.MethodGet,
				automation.GatewayTurnsPath+"/"+turnID,
				automation.TurnRequest{},
				tokenID,
			)
			if err != nil {
				return status, false, err
			}
			if code != http.StatusOK {
				return status, false, fmt.Errorf("gateway automation status response: %d", code)
			}
		}
	}
}

func (h *Handler) forwardAutomationTurn(
	ctx context.Context,
	method, path string,
	payload automation.TurnRequest,
	tokenID string,
) (automation.TurnStatus, int, error) {
	gateway.mu.Lock()
	pidData := copyPidData(gateway.pidData)
	gateway.mu.Unlock()
	if pidData == nil || strings.TrimSpace(pidData.Token) == "" {
		return automation.TurnStatus{}, 0, errors.New("gateway control token is unavailable")
	}

	var body io.Reader = http.NoBody
	if method == http.MethodPost {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return automation.TurnStatus{}, 0, err
		}
		body = bytes.NewReader(encoded)
	}
	target := *h.gatewayProxyURL()
	target.Path = path
	target.RawQuery = ""
	request, err := http.NewRequestWithContext(ctx, method, target.String(), body)
	if err != nil {
		return automation.TurnStatus{}, 0, err
	}
	request.Header.Set("Authorization", "Bearer "+pidData.Token)
	request.Header.Set("X-Compa-Automation-Token-ID", tokenID)
	if method == http.MethodPost {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := automationGatewayHTTPClient.Do(request)
	if err != nil {
		return automation.TurnStatus{}, 0, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, automationGatewayBodyLimit))
	if err != nil {
		return automation.TurnStatus{}, 0, err
	}
	if response.StatusCode >= http.StatusInternalServerError {
		return automation.TurnStatus{}, 0, fmt.Errorf("gateway response: %d", response.StatusCode)
	}
	if response.StatusCode == http.StatusNotFound {
		return automation.TurnStatus{}, http.StatusNotFound, nil
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return automation.TurnStatus{}, 0, fmt.Errorf("gateway response: %d", response.StatusCode)
	}
	var status automation.TurnStatus
	if err := json.Unmarshal(data, &status); err != nil || status.TurnID == "" || status.Status == "" {
		return automation.TurnStatus{}, 0, errors.New("invalid gateway automation response")
	}
	return status, response.StatusCode, nil
}
