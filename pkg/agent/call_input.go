package agent

import "github.com/kayiik/compa/pkg/bus"

func fromVoiceCall(inbound bus.InboundContext) bool {
	return inbound.Raw[bus.MetadataKeyOrigin] == bus.OriginCall
}
