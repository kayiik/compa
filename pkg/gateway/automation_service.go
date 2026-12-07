package gateway

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/kayiik/compa/pkg/agent"
	"github.com/kayiik/compa/pkg/automation"
	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/config"
	runtimeevents "github.com/kayiik/compa/pkg/events"
)

const (
	automationTurnTTL        = 24 * time.Hour
	automationEventBuffer    = 1024
	automationMaxRequestBody = 1 << 20
	automationCompletedReply = "Turn completed."
)

// automationService is the private endpoint the launcher uses after it has
// validated a trigger token. It submits normal inbound messages and follows
// the existing runtime events rather than executing an agent turn itself.
type automationService struct {
	messageBus *bus.MessageBus
	authToken  string

	mu           sync.Mutex
	turns        map[string]*automationTurn
	runtimeTurns map[string]map[string]struct{}
	sub          runtimeevents.Subscription
}

type automationTurn struct {
	tokenID string
	status  automation.TurnStatus
	updated time.Time
}

func newAutomationService(
	messageBus *bus.MessageBus,
	eventBus runtimeevents.Bus,
	authToken string,
) (*automationService, error) {
	if messageBus == nil || eventBus == nil || strings.TrimSpace(authToken) == "" {
		return nil, errors.New("automation service requires a message bus, event bus and control token")
	}
	service := &automationService{
		messageBus:   messageBus,
		authToken:    authToken,
		turns:        make(map[string]*automationTurn),
		runtimeTurns: make(map[string]map[string]struct{}),
	}
	sub, err := eventBus.Channel().Source("agent").OfKind(
		runtimeevents.KindAgentTurnStart,
		runtimeevents.KindAgentSteeringInjected,
		runtimeevents.KindAgentTurnEnd,
		runtimeevents.KindAgentInputCancelled,
		runtimeevents.KindApprovalRequested,
		runtimeevents.KindApprovalResolved,
		runtimeevents.KindQuestionWaiting,
		runtimeevents.KindQuestionResolved,
	).Subscribe(context.Background(), runtimeevents.SubscribeOptions{
		Name:         "automation-turns",
		Buffer:       automationEventBuffer,
		Backpressure: runtimeevents.Block,
		Concurrency:  runtimeevents.Locked,
	}, service.handleRuntimeEvent)
	if err != nil {
		return nil, fmt.Errorf("subscribe automation turn tracker: %w", err)
	}
	service.sub = sub
	return service, nil
}

func (s *automationService) Close() {
	if s == nil || s.sub == nil {
		return
	}
	_ = s.sub.Close()
}

func (s *automationService) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		writeAutomationError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	switch {
	case r.Method == http.MethodPost && r.URL.Path == automation.GatewayTurnsPath:
		s.handleSubmit(w, r)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, automation.GatewayTurnsPath+"/"):
		s.handleStatus(w, r)
	default:
		writeAutomationError(w, http.StatusNotFound, "not found")
	}
}

func (s *automationService) authorized(r *http.Request) bool {
	const prefix = "Bearer "
	got := strings.TrimPrefix(r.Header.Get("Authorization"), prefix)
	return strings.HasPrefix(r.Header.Get("Authorization"), prefix) &&
		subtle.ConstantTimeCompare([]byte(got), []byte(s.authToken)) == 1
}

func (s *automationService) handleSubmit(w http.ResponseWriter, r *http.Request) {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, automationMaxRequestBody))
	decoder.DisallowUnknownFields()
	var req automation.TurnRequest
	if err := decoder.Decode(&req); err != nil {
		writeAutomationError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeAutomationError(w, http.StatusBadRequest, "request body must contain one JSON object")
		return
	}
	req, err := automation.ValidateTurnRequest(req)
	if err != nil {
		writeAutomationError(w, http.StatusBadRequest, err.Error())
		return
	}
	if tokenID := strings.TrimSpace(r.Header.Get("X-Compa-Automation-Token-ID")); tokenID == "" || tokenID != req.TokenID {
		writeAutomationError(w, http.StatusForbidden, "invalid automation token context")
		return
	}

	turn := &automationTurn{
		tokenID: req.TokenID,
		status: automation.TurnStatus{
			TurnID: req.ID,
			Status: automation.StatusQueued,
		},
		updated: time.Now().UTC(),
	}
	s.mu.Lock()
	s.pruneLocked(time.Now())
	if _, exists := s.turns[req.ID]; exists {
		s.mu.Unlock()
		writeAutomationError(w, http.StatusConflict, "turn already exists")
		return
	}
	s.turns[req.ID] = turn
	s.mu.Unlock()

	webSession := automation.WebSessionID(req.TokenID, req.Session)
	msg := bus.InboundMessage{
		Context: bus.InboundContext{
			Channel:       config.ChannelWeb,
			ChatID:        "web:" + webSession,
			ChatType:      "direct",
			SenderID:      "automation:" + req.TokenID,
			MessageID:     req.ID,
			SenderIsOwner: true,
			Raw: map[string]string{
				bus.MetadataKeyAutomation: bus.AutomationMarkerTrue,
				bus.MetadataKeyOrigin:     automation.Origin(req.TokenName),
			},
		},
		Sender: bus.SenderInfo{
			Platform:    "automation",
			PlatformID:  req.TokenID,
			CanonicalID: "automation:" + req.TokenID,
			DisplayName: req.TokenName,
		},
		Content:    req.Message,
		SessionKey: automation.SessionKey(req.TokenID, req.Session),
	}
	if err := s.messageBus.PublishInbound(r.Context(), msg); err != nil {
		s.mu.Lock()
		s.setStatusLocked(turn, automation.TurnStatus{
			TurnID: req.ID,
			Status: automation.StatusFailed,
			Error:  "could not queue the automation turn",
		})
		s.mu.Unlock()
		writeAutomationError(w, http.StatusServiceUnavailable, "could not queue the automation turn")
		return
	}

	// The shared gateway server has a 30-second write timeout. The launcher
	// owns any requested long wait by polling this private status endpoint.
	writeAutomationJSON(w, http.StatusAccepted, s.snapshot(req.ID, req.TokenID))
}

func (s *automationService) handleStatus(w http.ResponseWriter, r *http.Request) {
	turnID := strings.TrimPrefix(r.URL.Path, automation.GatewayTurnsPath+"/")
	if turnID == "" || strings.Contains(turnID, "/") {
		writeAutomationError(w, http.StatusNotFound, "not found")
		return
	}
	tokenID := strings.TrimSpace(r.Header.Get("X-Compa-Automation-Token-ID"))
	status, found := s.statusForToken(turnID, tokenID)
	if !found {
		writeAutomationError(w, http.StatusNotFound, "turn not found")
		return
	}
	writeAutomationJSON(w, http.StatusOK, status)
}

func (s *automationService) snapshot(turnID, tokenID string) automation.TurnStatus {
	status, found := s.statusForToken(turnID, tokenID)
	if !found {
		return automation.TurnStatus{TurnID: turnID, Status: automation.StatusFailed, Error: "turn not found"}
	}
	return status
}

func (s *automationService) statusForToken(turnID, tokenID string) (automation.TurnStatus, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(time.Now())
	turn := s.turns[turnID]
	if turn == nil || turn.tokenID != tokenID {
		return automation.TurnStatus{}, false
	}
	return turn.status, true
}

func (s *automationService) handleRuntimeEvent(_ context.Context, evt runtimeevents.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(time.Now())
	// A subturn inherits the root inbound message IDs. Its lifecycle must not
	// complete the externally visible turn before the root turn returns.
	if evt.Correlation.ParentTurnID != "" {
		return nil
	}

	switch payload := evt.Payload.(type) {
	case agent.TurnStartPayload:
		s.bindRuntimeTurnLocked(evt.Scope.TurnID, payload.MessageIDs)
		s.setStatusForIDsLocked(payload.MessageIDs, automation.StatusRunning, "", "")
	case agent.SteeringInjectedPayload:
		s.bindRuntimeTurnLocked(evt.Scope.TurnID, payload.MessageIDs)
		s.setStatusForIDsLocked(payload.MessageIDs, automation.StatusRunning, "", "")
	case agent.TurnEndPayload:
		ids := payload.MessageIDs
		if tracked := s.runtimeTurns[evt.Scope.TurnID]; len(tracked) > 0 {
			for id := range tracked {
				ids = append(ids, id)
			}
		}
		status := automation.StatusCompleted
		if payload.Status == agent.TurnEndStatusError {
			status = automation.StatusFailed
		} else if payload.Status == agent.TurnEndStatusAborted {
			status = automation.StatusAborted
		}
		reply := payload.FinalContent
		if status == automation.StatusCompleted && strings.TrimSpace(reply) == "" {
			reply = automationCompletedReply
		}
		s.setStatusForIDsLocked(ids, status, reply, payload.Error)
		delete(s.runtimeTurns, evt.Scope.TurnID)
	case agent.InputCancelledPayload:
		s.setStatusForIDsLocked(payload.MessageIDs, automation.StatusAborted, "", "")
	default:
		switch evt.Kind {
		case runtimeevents.KindApprovalRequested:
			s.setStatusForRuntimeTurnLocked(evt.Scope.TurnID, automation.StatusWaitingApproval,
				"Waiting for approval in the owner's chat.", "")
		case runtimeevents.KindApprovalResolved:
			s.resumeRuntimeTurnLocked(evt.Scope.TurnID, automation.StatusWaitingApproval)
		case runtimeevents.KindQuestionWaiting:
			s.setStatusForRuntimeTurnLocked(evt.Scope.TurnID, automation.StatusWaitingInput,
				"Waiting for input in the owner's chat.", "")
		case runtimeevents.KindQuestionResolved:
			s.resumeRuntimeTurnLocked(evt.Scope.TurnID, automation.StatusWaitingInput)
		}
	}
	return nil
}

func (s *automationService) bindRuntimeTurnLocked(runtimeTurnID string, ids []string) {
	if runtimeTurnID == "" {
		return
	}
	tracked := s.runtimeTurns[runtimeTurnID]
	if tracked == nil {
		tracked = make(map[string]struct{})
		s.runtimeTurns[runtimeTurnID] = tracked
	}
	for _, id := range ids {
		if _, ok := s.turns[id]; ok {
			tracked[id] = struct{}{}
		}
	}
}

func (s *automationService) setStatusForRuntimeTurnLocked(runtimeTurnID, status, reply, failure string) {
	for id := range s.runtimeTurns[runtimeTurnID] {
		if turn := s.turns[id]; turn != nil && !automation.IsTerminal(turn.status.Status) {
			s.setStatusLocked(turn, automation.TurnStatus{TurnID: id, Status: status, Reply: reply, Error: failure})
		}
	}
}

func (s *automationService) resumeRuntimeTurnLocked(runtimeTurnID, waitingStatus string) {
	for id := range s.runtimeTurns[runtimeTurnID] {
		if turn := s.turns[id]; turn != nil && turn.status.Status == waitingStatus {
			s.setStatusLocked(turn, automation.TurnStatus{TurnID: id, Status: automation.StatusRunning})
		}
	}
}

func (s *automationService) setStatusForIDsLocked(ids []string, status, reply, failure string) {
	seen := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		if _, duplicate := seen[id]; duplicate {
			continue
		}
		seen[id] = struct{}{}
		if turn := s.turns[id]; turn != nil && !automation.IsTerminal(turn.status.Status) {
			s.setStatusLocked(turn, automation.TurnStatus{TurnID: id, Status: status, Reply: reply, Error: failure})
		}
	}
}

func (s *automationService) setStatusLocked(turn *automationTurn, status automation.TurnStatus) {
	if turn.status == status {
		return
	}
	turn.status = status
	turn.updated = time.Now().UTC()
}

func (s *automationService) pruneLocked(now time.Time) {
	for id, turn := range s.turns {
		age := now.Sub(turn.updated)
		if !automation.IsTerminal(turn.status.Status) {
			if age > automationTurnTTL {
				s.setStatusLocked(turn, automation.TurnStatus{
					TurnID: id,
					Status: automation.StatusFailed,
					Error:  "automation turn expired before reaching a terminal state",
				})
			}
			continue
		}
		if age > automationTurnTTL {
			delete(s.turns, id)
		}
	}
	for runtimeID, ids := range s.runtimeTurns {
		for id := range ids {
			if _, exists := s.turns[id]; !exists {
				delete(ids, id)
			}
		}
		if len(ids) == 0 {
			delete(s.runtimeTurns, runtimeID)
		}
	}
}

func writeAutomationJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeAutomationError(w http.ResponseWriter, status int, message string) {
	writeAutomationJSON(w, status, map[string]string{"error": message})
}
