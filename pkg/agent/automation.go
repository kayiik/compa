package agent

import (
	"strings"

	"github.com/kayiik/compa/pkg/bus"
)

func inboundOrigin(inbound *bus.InboundContext) string {
	if inbound == nil || inbound.Raw == nil {
		return ""
	}
	return strings.TrimSpace(inbound.Raw[bus.MetadataKeyOrigin])
}
