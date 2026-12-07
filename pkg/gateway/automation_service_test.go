package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kayiik/compa/pkg/agent"
	"github.com/kayiik/compa/pkg/automation"
	"github.com/kayiik/compa/pkg/bus"
	runtimeevents "github.com/kayiik/compa/pkg/events"
)

func newTestAutomationService(messageBus *bus.MessageBus) *automationService {
	return &automationService{
		messageBus:   messageBus,
		authToken:    "gateway-control-token",
		turns:        make(map[string]*automationTurn),
		runtimeTurns: make(map[string]map[string]struct{}),
	}
}

func submitAutomationTurn(t *testing.T, service *automationService, req automation.TurnRequest) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	httpReq := httptest.NewRequest(http.MethodPost, automation.GatewayTurnsPath, bytes.NewReader(body))
	httpReq.Header.Set("Authorization", "Bearer gateway-control-token")
	httpReq.Header.Set("X-Compa-Automation-Token-ID", req.TokenID)
	recorder := httptest.NewRecorder()
	service.ServeHTTP(recorder, httpReq)
	return recorder
}

func TestAutomationServiceInjectsAProtectedInboundMessage(t *testing.T) {
	messageBus := bus.NewMessageBus()
	service := newTestAutomationService(messageBus)
	response := submitAutomationTurn(t, service, automation.TurnRequest{
		ID:          "turn_123",
		TokenID:     "at_123",
		TokenName:   "nightly report",
		Session:     "reports",
		Message:     "create the report",
		WaitSeconds: automation.MaxWaitSeconds,
	})
	if response.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var status automation.TurnStatus
	if err := json.Unmarshal(response.Body.Bytes(), &status); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if status.TurnID != "turn_123" || status.Status != automation.StatusQueued {
		t.Fatalf("status = %#v", status)
	}

	message := <-messageBus.InboundChan()
	if message.Content != "create the report" || message.SessionKey != automation.SessionKey("at_123", "reports") {
		t.Fatalf("inbound message = %#v", message)
	}
	if message.Context.Channel != "web" || message.Context.ChatID != "web:"+automation.WebSessionID("at_123", "reports") || !message.Context.SenderIsOwner {
		t.Fatalf("inbound context = %#v", message.Context)
	}
	if message.Context.Raw[bus.MetadataKeyAutomation] != bus.AutomationMarkerTrue ||
		message.Context.Raw[bus.MetadataKeyOrigin] != "automation:nightly report" {
		t.Fatalf("inbound metadata = %#v", message.Context.Raw)
	}
}

func TestAutomationServiceScopesIdenticalSessionsToTheirTriggerToken(t *testing.T) {
	messageBus := bus.NewMessageBus()
	service := newTestAutomationService(messageBus)
	first := automation.TurnRequest{ID: "turn_first", TokenID: "at_first", TokenName: "first", Session: "reports", Message: "first"}
	second := automation.TurnRequest{ID: "turn_second", TokenID: "at_second", TokenName: "second", Session: "reports", Message: "second"}

	if response := submitAutomationTurn(t, service, first); response.Code != http.StatusAccepted {
		t.Fatalf("first submit status = %d", response.Code)
	}
	firstMessage := <-messageBus.InboundChan()
	if response := submitAutomationTurn(t, service, second); response.Code != http.StatusAccepted {
		t.Fatalf("second submit status = %d", response.Code)
	}
	secondMessage := <-messageBus.InboundChan()

	if firstMessage.SessionKey == secondMessage.SessionKey || firstMessage.Context.ChatID == secondMessage.Context.ChatID {
		t.Fatalf("token sessions overlapped: first=%#v second=%#v", firstMessage, secondMessage)
	}
}

func TestAutomationServiceIgnoresChildTurnLifecycle(t *testing.T) {
	messageBus := bus.NewMessageBus()
	service := newTestAutomationService(messageBus)
	submitAutomationTurn(t, service, automation.TurnRequest{
		ID: "turn_child", TokenID: "at_owner", TokenName: "owner", Session: "reports", Message: "go",
	})
	<-messageBus.InboundChan()

	if err := service.handleRuntimeEvent(context.Background(), runtimeevents.Event{
		Kind:    runtimeevents.KindAgentTurnStart,
		Scope:   runtimeevents.Scope{TurnID: "root"},
		Payload: agent.TurnStartPayload{MessageIDs: []string{"turn_child"}},
	}); err != nil {
		t.Fatalf("root start event error = %v", err)
	}
	if err := service.handleRuntimeEvent(context.Background(), runtimeevents.Event{
		Kind:        runtimeevents.KindAgentTurnEnd,
		Scope:       runtimeevents.Scope{TurnID: "child"},
		Correlation: runtimeevents.Correlation{ParentTurnID: "root"},
		Payload: agent.TurnEndPayload{
			Status:       agent.TurnEndStatusCompleted,
			MessageIDs:   []string{"turn_child"},
			FinalContent: "child reply",
		},
	}); err != nil {
		t.Fatalf("child end event error = %v", err)
	}
	status, found := service.statusForToken("turn_child", "at_owner")
	if !found || status.Status != automation.StatusRunning {
		t.Fatalf("status after child end = %#v, found=%v", status, found)
	}
	if err := service.handleRuntimeEvent(context.Background(), runtimeevents.Event{
		Kind:  runtimeevents.KindAgentTurnEnd,
		Scope: runtimeevents.Scope{TurnID: "root"},
		Payload: agent.TurnEndPayload{
			Status:       agent.TurnEndStatusCompleted,
			MessageIDs:   []string{"turn_child"},
			FinalContent: "root reply",
		},
	}); err != nil {
		t.Fatalf("root end event error = %v", err)
	}
	status, found = service.statusForToken("turn_child", "at_owner")
	if !found || status.Status != automation.StatusCompleted || status.Reply != "root reply" {
		t.Fatalf("final status = %#v, found=%v", status, found)
	}
}

func TestAutomationServiceExpiresStalledActiveTurnWithoutDroppingIt(t *testing.T) {
	service := newTestAutomationService(bus.NewMessageBus())
	service.turns["turn_stalled"] = &automationTurn{
		tokenID: "at_owner",
		status:  automation.TurnStatus{TurnID: "turn_stalled", Status: automation.StatusRunning},
		updated: time.Now().Add(-automationTurnTTL - time.Second),
	}

	service.mu.Lock()
	service.pruneLocked(time.Now())
	service.mu.Unlock()
	status, found := service.statusForToken("turn_stalled", "at_owner")
	if !found || status.Status != automation.StatusFailed || status.Error == "" {
		t.Fatalf("stalled turn status = %#v, found=%v", status, found)
	}
}

func TestAutomationServiceReportsAReplyForResponseHandledCompletion(t *testing.T) {
	messageBus := bus.NewMessageBus()
	service := newTestAutomationService(messageBus)
	submitAutomationTurn(t, service, automation.TurnRequest{
		ID: "turn_handled", TokenID: "at_owner", TokenName: "owner", Session: "reports", Message: "go",
	})
	<-messageBus.InboundChan()

	if err := service.handleRuntimeEvent(context.Background(), runtimeevents.Event{
		Kind:    runtimeevents.KindAgentTurnStart,
		Scope:   runtimeevents.Scope{TurnID: "runtime_handled"},
		Payload: agent.TurnStartPayload{MessageIDs: []string{"turn_handled"}},
	}); err != nil {
		t.Fatalf("start event error = %v", err)
	}
	if err := service.handleRuntimeEvent(context.Background(), runtimeevents.Event{
		Kind:  runtimeevents.KindAgentTurnEnd,
		Scope: runtimeevents.Scope{TurnID: "runtime_handled"},
		Payload: agent.TurnEndPayload{
			Status:     agent.TurnEndStatusCompleted,
			MessageIDs: []string{"turn_handled"},
		},
	}); err != nil {
		t.Fatalf("end event error = %v", err)
	}
	status, found := service.statusForToken("turn_handled", "at_owner")
	if !found || status.Status != automation.StatusCompleted || status.Reply != automationCompletedReply {
		t.Fatalf("status = %#v, found=%v", status, found)
	}
}

func TestAutomationServicePollIsTokenScopedAndTracksTurnEvents(t *testing.T) {
	messageBus := bus.NewMessageBus()
	service := newTestAutomationService(messageBus)
	submitAutomationTurn(t, service, automation.TurnRequest{
		ID: "turn_456", TokenID: "at_owner", TokenName: "owner", Session: "reports", Message: "go",
	})
	<-messageBus.InboundChan()

	if err := service.handleRuntimeEvent(context.Background(), runtimeevents.Event{
		Kind:    runtimeevents.KindAgentTurnStart,
		Scope:   runtimeevents.Scope{TurnID: "runtime_1"},
		Payload: agent.TurnStartPayload{MessageIDs: []string{"turn_456"}},
	}); err != nil {
		t.Fatalf("start event error = %v", err)
	}
	if err := service.handleRuntimeEvent(context.Background(), runtimeevents.Event{
		Kind:  runtimeevents.KindApprovalRequested,
		Scope: runtimeevents.Scope{TurnID: "runtime_1"},
	}); err != nil {
		t.Fatalf("approval event error = %v", err)
	}

	wrong := httptest.NewRequest(http.MethodGet, automation.GatewayTurnsPath+"/turn_456", nil)
	wrong.Header.Set("Authorization", "Bearer gateway-control-token")
	wrong.Header.Set("X-Compa-Automation-Token-ID", "at_other")
	wrongResult := httptest.NewRecorder()
	service.ServeHTTP(wrongResult, wrong)
	if wrongResult.Code != http.StatusNotFound {
		t.Fatalf("wrong token status = %d, body = %s", wrongResult.Code, wrongResult.Body.String())
	}

	right := httptest.NewRequest(http.MethodGet, automation.GatewayTurnsPath+"/turn_456", nil)
	right.Header.Set("Authorization", "Bearer gateway-control-token")
	right.Header.Set("X-Compa-Automation-Token-ID", "at_owner")
	rightResult := httptest.NewRecorder()
	service.ServeHTTP(rightResult, right)
	if rightResult.Code != http.StatusOK {
		t.Fatalf("owner status = %d, body = %s", rightResult.Code, rightResult.Body.String())
	}
	var waiting automation.TurnStatus
	if err := json.Unmarshal(rightResult.Body.Bytes(), &waiting); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if waiting.Status != automation.StatusWaitingApproval || waiting.Reply == "" {
		t.Fatalf("waiting status = %#v", waiting)
	}
}
