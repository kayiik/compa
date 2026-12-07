package gateway

import (
	"context"
	"time"

	"github.com/kayiik/compa/pkg/agent"
	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/config"
	runtimeevents "github.com/kayiik/compa/pkg/events"
	"github.com/kayiik/compa/pkg/session/callrecord"
	"github.com/kayiik/compa/pkg/voicecall"
)

type callRuntimeFeed struct{ runtimeevents.Subscription }

func (f callRuntimeFeed) Healthy() bool {
	stats := f.Stats()
	return stats.Dropped == 0 && stats.Failed == 0 && stats.Panicked == 0 && stats.TimedOut == 0
}

func newCallService(al *agent.AgentLoop, messages *bus.MessageBus, load func() (*config.Config, error), target func(context.Context, *config.Config) (voicecall.TalkerTarget, error)) (*voicecall.Manager, error) {
	return voicecall.NewService(voicecall.ServiceOptions{
		Config: load, Target: target, Publish: messages.PublishInbound,
		Resolve: func(owner bus.InboundContext) (voicecall.SessionSeed, error) {
			view, err := al.ResolveInboundSession(owner)
			return voicecall.SessionSeed{SessionKey: view.SessionKey, AgentName: view.AgentName, History: view.History, CallRecords: &callrecord.Store{Dir: view.SessionsDir}}, err
		},
		Subscribe: func(ctx context.Context, key string, consume func(voicecall.ReasonerEvent) error) (voicecall.RuntimeFeed, error) {
			sub, err := al.RuntimeEvents().Source("agent").Scope(runtimeevents.ScopeFilter{SessionKey: key}).
				OfKind(runtimeevents.KindAgentTurnStart, runtimeevents.KindAgentSteeringInjected, runtimeevents.KindAgentTurnEnd,
					runtimeevents.KindAgentInputCancelled, runtimeevents.KindAgentToolExecStart, runtimeevents.KindApprovalRequested,
					runtimeevents.KindApprovalResolved, runtimeevents.KindQuestionWaiting, runtimeevents.KindQuestionResolved, runtimeevents.KindAgentError).
				Subscribe(ctx, runtimeevents.SubscribeOptions{Name: "voice-call", Buffer: 128, Timeout: time.Second}, func(_ context.Context, event runtimeevents.Event) error {
					if normalized, ok := voiceCallEvent(event); ok {
						return consume(normalized)
					}
					return nil
				})
			if err != nil {
				return nil, err
			}
			return callRuntimeFeed{sub}, nil
		},
		Notice: func(ctx context.Context, owner bus.InboundContext, message string) error {
			return messages.PublishOutbound(ctx, bus.OutboundMessage{Channel: owner.Channel, ChatID: owner.ChatID, Context: owner, Content: message})
		},
	})
}
