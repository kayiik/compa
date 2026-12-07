//go:build whatsapp

package whatsapp

import (
	detached "github.com/kayiik/compa/modules/whatsapp/pkg/whatsapp"
	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/config"
)

type WhatsAppChannel = detached.WhatsAppChannel

var ErrNotLinked = detached.ErrNotLinked

func NewWhatsAppChannel(bc *config.Channel, name string, bus *bus.MessageBus, storePath string) *WhatsAppChannel {
	return detached.NewWhatsAppChannel(bc, name, bus, storePath)
}
