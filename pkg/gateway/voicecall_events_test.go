package gateway

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kayiik/compa/pkg/agent"
	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/config"
	runtimeevents "github.com/kayiik/compa/pkg/events"
	"github.com/kayiik/compa/pkg/providers"
	"github.com/kayiik/compa/pkg/realtime"
	"github.com/kayiik/compa/pkg/realtime/fake"
	"github.com/kayiik/compa/pkg/session"
	"github.com/kayiik/compa/pkg/voicecall"
)

func TestVoiceCallEventNormalizesOnlyTypedRootEvents(t *testing.T) {
	scope := runtimeevents.Scope{SessionKey: session.BuildOpaqueSessionKey("event-test"), TurnID: "turn-1"}
	for _, tc := range []struct {
		kind    runtimeevents.Kind
		payload any
	}{
		{runtimeevents.KindAgentTurnStart, agent.TurnStartPayload{MessageIDs: []string{"m1"}}},
		{runtimeevents.KindAgentInputCancelled, agent.InputCancelledPayload{MessageIDs: []string{"m1"}}},
		{runtimeevents.KindAgentSteeringInjected, agent.SteeringInjectedPayload{MessageIDs: []string{"m2"}}},
		{runtimeevents.KindAgentTurnEnd, agent.TurnEndPayload{Status: agent.TurnEndStatusAborted, MessageIDs: []string{"m1", "m2"}}},
		{runtimeevents.KindAgentToolExecStart, agent.ToolExecStartPayload{Tool: "read_file", Arguments: map[string]any{"secret": "not copied"}}},
		{runtimeevents.KindApprovalRequested, agent.ApprovalRequestedPayload{ApprovalID: "a1", Tool: "write_file"}},
		{runtimeevents.KindApprovalResolved, agent.ApprovalResolvedPayload{ApprovalID: "a1", Resolution: "approved"}},
		{runtimeevents.KindQuestionWaiting, agent.QuestionRequestedPayload{QuestionID: "q1", Questions: []bus.Question{{Question: "Which?", Options: []bus.QuestionOption{{Label: "one"}}}}}},
		{runtimeevents.KindQuestionResolved, agent.QuestionResolvedPayload{QuestionID: "q1", Outcome: bus.QuestionAnswered}},
		{runtimeevents.KindAgentError, agent.ErrorPayload{Message: "not a terminal failure"}},
	} {
		event := runtimeevents.Event{Kind: tc.kind, Source: runtimeevents.Source{Component: "agent"}, Scope: scope, Payload: tc.payload}
		got, ok := voiceCallEvent(event)
		if !ok || got.SessionKey != scope.SessionKey || got.TurnID != scope.TurnID {
			t.Fatalf("normalize %s: %+v, %v", tc.kind, got, ok)
		}
		if tc.kind == runtimeevents.KindQuestionWaiting && (got.Kind != runtimeevents.KindQuestionRequested || got.PromptID != "q1") {
			t.Fatal("readiness did not map to question announcement")
		}
		event.Correlation.ParentTurnID = "parent"
		if _, ok := voiceCallEvent(event); ok {
			t.Fatal("sub-turn affected root call task")
		}
		event.Correlation.ParentTurnID = ""
		event.Payload = struct{}{}
		if _, ok := voiceCallEvent(event); ok {
			t.Fatal("unknown payload accepted")
		}
	}
	if _, ok := voiceCallEvent(runtimeevents.Event{Kind: runtimeevents.KindQuestionRequested, Source: runtimeevents.Source{Component: "agent"}, Scope: scope, Payload: agent.QuestionRequestedPayload{QuestionID: "pre-hook"}}); ok {
		t.Fatal("pre-hook question request treated as readiness")
	}
}

type serviceCallReasoner struct{}

func (serviceCallReasoner) GetDefaultModel() string { return "test-model" }
func (serviceCallReasoner) Chat(context.Context, []providers.Message, []providers.ToolDefinition, string, map[string]any) (*providers.LLMResponse, error) {
	return &providers.LLMResponse{Content: "Gateway service result."}, nil
}

func TestVoiceCallServiceUsesTheRealSessionRouteAndRuntimeFeed(t *testing.T) {
	t.Setenv(config.EnvHome, t.TempDir())
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Workspace = t.TempDir()
	cfg.Agents.Defaults.ModelName = "test-model"
	cfg.Voice.Call.Target = "fake/gpt-live-1"
	messages := bus.NewMessageBus()
	defer messages.Close()
	al := agent.NewAgentLoop(cfg, messages, serviceCallReasoner{})
	defer al.Close()
	talker := fake.New(realtime.Transcript{Speaker: realtime.SpeakerUser, Text: "check the plan", StartMs: 0, EndMs: 500}, realtime.Transcript{Speaker: realtime.SpeakerUser, Text: "next", StartMs: 1000, EndMs: 1100}, realtime.Delegation{ID: "d1", OffsetMs: 1000})
	service, err := newCallService(al, messages, func() (*config.Config, error) { return cfg, nil }, func(context.Context, *config.Config) (voicecall.TalkerTarget, error) {
		return voicecall.TalkerTarget{Talker: talker, Config: realtime.Config{Model: "fake"}, Provider: "fake", Model: "fake"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	runDone := make(chan error, 1)
	go func() { runDone <- al.Run(ctx) }()
	defer func() {
		cancel()
		select {
		case <-runDone:
		case <-time.After(3 * time.Second):
			t.Error("agent loop did not stop")
		}
	}()
	stream, err := service.Open(ctx, voicecall.Start{SessionID: "service-session", Owner: bus.InboundContext{Channel: "web", ChatID: "web:service-session", ChatType: "direct", SenderID: "web-user", SenderIsOwner: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = stream.Close("owner")
		select {
		case <-stream.Done():
		case <-ctx.Done():
		}
	}()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-stream.Events():
		case <-tick.C:
			for _, command := range talker.Sessions()[0].Commands() {
				if command.Kind == "commentary" && strings.Contains(command.Text, "Gateway service result.") {
					return
				}
			}
		case <-ctx.Done():
			t.Fatal("actual session route/runtime feed did not deliver the delegated result")
		}
	}
}

type callReasonerProvider struct {
	mu               sync.Mutex
	calls            int
	started, release chan struct{}
}

func (*callReasonerProvider) GetDefaultModel() string { return "test-model" }
func (p *callReasonerProvider) Chat(ctx context.Context, _ []providers.Message, _ []providers.ToolDefinition, _ string, _ map[string]any) (*providers.LLMResponse, error) {
	p.mu.Lock()
	p.calls++
	call := p.calls
	p.mu.Unlock()
	if call == 1 {
		close(p.started)
		select {
		case <-p.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return &providers.LLMResponse{Content: "Outdated Friday result."}, nil
	}
	return &providers.LLMResponse{Content: "Updated Thursday result."}, nil
}

func TestVoiceCallBridgeCorrelatesARealAgentCorrection(t *testing.T) {
	t.Setenv(config.EnvHome, t.TempDir())
	cfg := config.DefaultConfig()
	cfg.Agents.Defaults.Workspace = t.TempDir()
	cfg.Agents.Defaults.ModelName = "test-model"
	cfg.Agents.Defaults.MaxToolIterations = 3
	msgBus := bus.NewMessageBus()
	defer msgBus.Close()
	provider := &callReasonerProvider{started: make(chan struct{}), release: make(chan struct{})}
	al := agent.NewAgentLoop(cfg, msgBus, provider)
	defer al.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	key := session.BuildOpaqueSessionKey("real-bridge-test")
	sub, events, err := al.RuntimeEvents().Scope(runtimeevents.ScopeFilter{SessionKey: key}).SubscribeChan(ctx, runtimeevents.SubscribeOptions{Name: "call-test", Buffer: 64})
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	talker := fake.New()
	if _, err := talker.Start(ctx, realtime.Config{Model: "fake"}); err != nil {
		t.Fatal(err)
	}
	fakeSession := talker.Sessions()[0]
	defer fakeSession.Close(context.Background())
	call, err := voicecall.New(voicecall.Options{ID: "call-1", SessionKey: key, Owner: bus.InboundContext{Channel: "web", ChatID: "web:s1", ChatType: "direct", SenderID: "owner", SenderIsOwner: true},
		Talker: fakeSession, Config: cfg, Publish: msgBus.PublishInbound})
	if err != nil {
		t.Fatal(err)
	}
	runDone := make(chan error, 1)
	go func() { runDone <- al.Run(ctx) }()
	defer func() {
		cancel()
		select {
		case <-runDone:
		case <-time.After(3 * time.Second):
			t.Error("agent loop did not stop")
		}
	}()
	if err := call.Delegate(ctx, realtime.Delegation{ID: "d1", Text: "check Friday"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-provider.started:
	case <-ctx.Done():
		t.Fatal("reasoner did not start")
	}
	if err := call.Delegate(ctx, realtime.Delegation{ID: "d2", Text: "Thursday, not Friday"}); err != nil {
		t.Fatal(err)
	}
	released := false
	for {
		select {
		case event := <-events:
			if event.Kind == runtimeevents.KindAgentInterruptReceived && !released {
				close(provider.release)
				released = true
			}
			if normalized, ok := voiceCallEvent(event); ok {
				if err := call.Observe(ctx, normalized); err != nil {
					t.Fatal(err)
				}
			}
			if tasks := call.Tasks(); len(tasks) == 1 && tasks[0].Status == voicecall.TaskDone {
				commands := fakeSession.Commands()
				for _, command := range commands {
					if command.Kind == "commentary" && command.Text == "Result: Outdated Friday result." {
						t.Fatal("obsolete result spoken")
					}
				}
				last := commands[len(commands)-1]
				if last.Kind != "commentary" || last.DelegationID != "d2" || last.Text != "Result: Updated Thursday result." {
					t.Fatalf("current result: %+v", last)
				}
				return
			}
		case <-ctx.Done():
			t.Fatal("real reasoner correction did not reach the call bridge")
		}
	}
}
