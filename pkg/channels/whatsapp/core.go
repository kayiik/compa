//go:build !whatsapp

// Package whatsapp is unavailable by default. The implementation is
// detached behind the optional "whatsapp" build tag.
package whatsapp

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/kayiik/compa/pkg/config"
)

var ErrNotLinked = errors.New("WhatsApp support is not included in this build")

func StorePath(cfg *config.Config, settings *config.WhatsAppSettings) string {
	if settings != nil && settings.SessionStorePath != "" {
		return settings.SessionStorePath
	}
	return filepath.Join(cfg.WorkspacePath(), "whatsapp")
}

func Linked(context.Context, string) (string, error) {
	return "", ErrNotLinked
}

func Link(context.Context, string, func(string)) (string, error) {
	return "", ErrNotLinked
}
