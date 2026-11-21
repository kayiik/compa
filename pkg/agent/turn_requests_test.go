package agent

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/config"
	runtimeevents "github.com/kayiik/compa/pkg/events"
	"github.com/kayiik/compa/pkg/providers"
	"github.com/kayiik/compa/pkg/session"
)

type correlationProvider struct {
	first func()
	calls int
}

func (p *correlationProvider) GetDefaultModel() string { return "test-model" }
func (p *correlationProvider) Chat(context.Context, []providers.Message, []providers.ToolDefinition, string, map[string]any) (*providers.LLMResponse, error) {
	p.calls++
	if p.calls == 1 && p.first != nil {
		p.first()
		return &providers.LLMResponse{Content: "before the correction"}, nil
	}
	return &providers.LLMResponse{Content: "after the correction"}, nil
}

func TestRuntimeRequestIDsCorrelateAppliedSteeringWithoutATurnObserver(t *testing.T) {
	t.Setenv(config.EnvHome, t.TempDir())
	provider := &correlationProvider{}
	al, _ := newDispatchTestLoop(t, provider)
	agent := al.GetRegistry().GetDefaultAgent()
	provider.first = func() {
		if err := al.enqueueSteeringMessage("correlated", agent.ID, providers.Message{Role: "user", Content: "Thursday, not Friday", MessageID: "correction-2"}); err != nil {
			t.Error(err)
		}
	}
	events, closeEvents := subscribeRuntimeEventsForTest(t, al, 8, runtimeevents.KindAgentTurnStart, runtimeevents.KindAgentSteeringInjected, runtimeevents.KindAgentTurnEnd)
	defer closeEvents()
	_, err := al.runAgentLoop(context.Background(), agent, processOptions{Dispatch: DispatchRequest{
		SessionKey: "correlated", UserMessage: "Friday", InboundContext: &bus.InboundContext{Channel: "web", ChatID: "web:s1", MessageID: "request-1", SenderIsOwner: true},
	}, NoHistory: true, SkipInitialSteeringPoll: true})
	if err != nil {
		t.Fatal(err)
	}
	observed := collectRuntimeEventStream(events)
	if len(observed) != 3 {
		t.Fatalf("correlation events: %+v", observed)
	}
	start := observed[0].Payload.(TurnStartPayload)
	steering := observed[1].Payload.(SteeringInjectedPayload)
	end := observed[2].Payload.(TurnEndPayload)
	if !slices.Equal(start.MessageIDs, []string{"request-1"}) || !slices.Equal(steering.MessageIDs, []string{"correction-2"}) || !slices.Equal(end.MessageIDs, []string{"request-1", "correction-2"}) {
		t.Fatalf("start=%v steering=%v end=%v", start.MessageIDs, steering.MessageIDs, end.MessageIDs)
	}
	if end.Status != TurnEndStatusCompleted || end.FinalContent != "after the correction" {
		t.Fatalf("terminal result = %+v", end)
	}
	if observed[0].Scope.TurnID != observed[2].Scope.TurnID || observed[1].Scope.SessionKey != "correlated" {
		t.Fatal("event ownership changed")
	}
}

func TestRuntimeRequestIDsContinuationStartsWithItsOwnInputs(t *testing.T) {
	t.Setenv(config.EnvHome, t.TempDir())
	al, _ := newDispatchTestLoop(t, &simpleMockProvider{response: "continued"})
	events, closeEvents := subscribeRuntimeEventsForTest(t, al, 8, runtimeevents.KindAgentTurnStart, runtimeevents.KindAgentSteeringInjected, runtimeevents.KindAgentTurnEnd)
	defer closeEvents()
	_, err := al.runAgentLoop(context.Background(), al.GetRegistry().GetDefaultAgent(), processOptions{
		Dispatch:  DispatchRequest{SessionKey: "continued", InboundContext: &bus.InboundContext{MessageID: "previous-turn"}},
		NoHistory: true, SkipInitialSteeringPoll: true,
		InitialSteeringMessages: []providers.Message{{Role: "user", Content: "new", MessageID: "new-1"}, {Role: "user", Content: "extra", MessageID: "new-2"}, {Role: "user", Content: "duplicate", MessageID: "new-1"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	observed := collectRuntimeEventStream(events)
	if len(observed) != 3 {
		t.Fatalf("correlation events: %+v", observed)
	}
	for _, ids := range [][]string{observed[0].Payload.(TurnStartPayload).MessageIDs, observed[1].Payload.(SteeringInjectedPayload).MessageIDs, observed[2].Payload.(TurnEndPayload).MessageIDs} {
		if !slices.Equal(ids, []string{"new-1", "new-2"}) {
			t.Fatalf("continuation inherited an old request or repeated an ID: %v", ids)
		}
	}
}

func TestRuntimeRequestIDsFailureKeepsOnlyTakenInputs(t *testing.T) {
	t.Setenv(config.EnvHome, t.TempDir())
	al, _ := newDispatchTestLoop(t, failingProvider{})
	events, closeEvents := subscribeRuntimeEventsForTest(t, al, 4, runtimeevents.KindAgentTurnStart, runtimeevents.KindAgentTurnEnd)
	defer closeEvents()
	_, err := al.runAgentLoop(context.Background(), al.GetRegistry().GetDefaultAgent(), processOptions{Dispatch: DispatchRequest{
		SessionKey: "failed", UserMessage: "request", InboundContext: &bus.InboundContext{MessageID: "failed-1"},
	}, NoHistory: true})
	if err == nil {
		t.Fatal("expected model failure")
	}
	observed := collectRuntimeEventStream(events)
	if len(observed) != 2 {
		t.Fatalf("correlation events: %+v", observed)
	}
	end := observed[1].Payload.(TurnEndPayload)
	if end.Status != TurnEndStatusError || !slices.Equal(end.MessageIDs, []string{"failed-1"}) {
		t.Fatalf("failed turn = %+v", end)
	}
}

func TestRuntimeRequestIDSnapshotDoesNotBorrowMutableStorage(t *testing.T) {
	ts := &turnState{}
	ts.addRequestIDs("", "first", "first")
	copy := ts.requestIDsSnapshot()
	copy[0] = "changed"
	ts.addRequestIDs("second")
	if !slices.Equal(ts.requestIDsSnapshot(), []string{"first", "second"}) {
		t.Fatal(errors.New("request IDs share payload storage"))
	}
}

func TestRuntimeInputCancellationAcknowledgesAQueuedStopWithoutStartingAModel(t *testing.T) {
	t.Setenv(config.EnvHome, t.TempDir())
	provider := &correlationProvider{}
	al, _ := newDispatchTestLoop(t, provider)
	for range cap(al.workerSem) {
		al.workerSem <- struct{}{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	events, closeEvents := subscribeRuntimeEventsForTest(t, al, 4, runtimeevents.KindAgentInputCancelled, runtimeevents.KindAgentTurnStart, runtimeevents.KindAgentTurnEnd)
	defer closeEvents()
	key := session.BuildOpaqueSessionKey("pending-call")
	msg := callMessage("work that has not started")
	msg.SessionKey = key
	msg.MessageID, msg.Context.MessageID = "queued-1", "queued-1"
	done := al.claimOrSteer(ctx, msg, key, al.GetRegistry().GetDefaultAgent().ID, false)
	if done == nil {
		t.Fatal("queued worker did not claim input")
	}
	stop := callMessage("/stop")
	stop.SessionKey = key
	stop.Context.Raw[bus.MetadataKeyCallControl] = bus.CallControlStop
	al.dispatchInbound(ctx, stop)
	select {
	case event := <-events:
		t.Fatalf("cancellation was confirmed before worker acknowledgement: %+v", event)
	default:
	}
	<-al.workerSem // let the queued worker acknowledge its pending stop
	event := receiveRuntimeEvent(t, events)
	if event.Kind != runtimeevents.KindAgentInputCancelled || !slices.Equal(event.Payload.(InputCancelledPayload).MessageIDs, []string{"queued-1"}) {
		t.Fatalf("pending cancellation: %+v", event)
	}
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("canceled worker did not exit")
	}
	if provider.calls != 0 {
		t.Fatal("canceled input started model work")
	}
	for len(al.workerSem) > 0 {
		<-al.workerSem
	}
}
