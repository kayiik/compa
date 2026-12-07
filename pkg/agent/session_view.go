package agent

import (
	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/providers"
	"path/filepath"
)

// SessionView resolves the same route/opaque session key as normal inbound
// dispatch without starting work or adding a message. Transports use the
// snapshot to seed context and subscribe before they publish their first input.
type SessionView struct {
	SessionKey, AgentName string
	SessionsDir           string
	History               []providers.Message
}

func (al *AgentLoop) ResolveInboundSession(inbound bus.InboundContext) (SessionView, error) {
	msg := bus.NormalizeInboundMessage(bus.InboundMessage{Context: inbound})
	instance, opts, err := al.messageTurnOptions(msg)
	if err != nil {
		return SessionView{}, err
	}
	return SessionView{SessionKey: opts.Dispatch.SessionKey, AgentName: instance.Name,
		SessionsDir: filepath.Join(instance.Workspace, "sessions"),
		History:     cloneProviderMessages(instance.Sessions.GetHistory(opts.Dispatch.SessionKey))}, nil
}
