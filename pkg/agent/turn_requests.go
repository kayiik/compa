package agent

import (
	"slices"

	"github.com/kayiik/compa/pkg/bus"
	runtimeevents "github.com/kayiik/compa/pkg/events"
)

// Request correlation belongs to the runtime turn, even when the channel has
// no TurnObserver. Payload snapshots must not share its mutable ID slice.
func (ts *turnState) addRequestIDs(ids ...string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for _, id := range ids {
		if id != "" && !slices.Contains(ts.requestIDs, id) {
			ts.requestIDs = append(ts.requestIDs, id)
		}
	}
}

func (ts *turnState) requestIDsSnapshot() []string {
	ts.mu.RLock()
	defer ts.mu.RUnlock()
	return slices.Clone(ts.requestIDs)
}

func (al *AgentLoop) reportInputCancellation(msg bus.InboundMessage, pending *turnState) {
	pending.mu.Lock()
	if pending.inputCancellationReported || len(pending.requestIDs) == 0 {
		pending.mu.Unlock()
		return
	}
	pending.inputCancellationReported = true
	ids := slices.Clone(pending.requestIDs)
	meta := HookMeta{AgentID: pending.agentID, SessionKey: pending.sessionKey, TurnID: pending.turnID,
		Source: "dispatch", TracePath: "input.cancelled", turnContext: &TurnContext{Inbound: cloneInboundContext(&msg.Context)}}
	pending.mu.Unlock()
	al.emitEvent(runtimeevents.KindAgentInputCancelled, meta, InputCancelledPayload{MessageIDs: ids})
}
