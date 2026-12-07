//go:build whatsapp

package whatsapp

import (
	"context"

	detached "github.com/kayiik/compa/modules/whatsapp/pkg/whatsapp"
	"github.com/kayiik/compa/pkg/config"
)

func StorePath(cfg *config.Config, settings *config.WhatsAppSettings) string {
	return detached.StorePath(cfg, settings)
}

func Linked(ctx context.Context, dir string) (string, error) {
	return detached.Linked(ctx, dir)
}

func Link(ctx context.Context, dir string, onCode func(string)) (string, error) {
	return detached.Link(ctx, dir, onCode)
}
