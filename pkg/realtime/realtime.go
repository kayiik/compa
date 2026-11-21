// Package realtime defines provider-neutral, full-duplex speech sessions.
// Credentials and provider endpoints belong to adapters, never this contract
// or the browser-facing event stream. Audio is mono PCM16 little-endian.
package realtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

type Rate int

const (
	Rate16k Rate = 16000
	Rate24k Rate = 24000
)

type Message struct {
	Role string
	Text string
}

type Config struct {
	Model        string
	Voice        string
	Language     string
	Instructions string
	History      []Message
	// Store is always false when Compa starts a session.
	Store bool
}

func (c Config) Validate() error {
	if strings.TrimSpace(c.Model) == "" {
		return errors.New("realtime: model is required")
	}
	for _, msg := range c.History {
		if msg.Role != "developer" && msg.Role != "user" && msg.Role != "assistant" {
			return fmt.Errorf("realtime: unsupported history role %q", msg.Role)
		}
	}
	return nil
}

type DelegationKind string

const (
	DelegationNative DelegationKind = "native"
	DelegationTool   DelegationKind = "tool"
)

type Capabilities struct {
	InputRate, OutputRate Rate
	Delegation            DelegationKind
	MaxAppendTokens       int
	SignalsInterruption   bool
}

func (c Capabilities) Validate() error {
	if (c.InputRate != Rate16k && c.InputRate != Rate24k) || (c.OutputRate != Rate16k && c.OutputRate != Rate24k) {
		return errors.New("realtime: PCM rate must be 16000 or 24000 Hz")
	}
	if c.Delegation != DelegationNative && c.Delegation != DelegationTool {
		return errors.New("realtime: unknown delegation kind")
	}
	if c.MaxAppendTokens <= 0 {
		return errors.New("realtime: append token limit must be positive")
	}
	return nil
}

var (
	ErrClosed       = errors.New("realtime: session closed")
	ErrBackpressure = errors.New("realtime: event buffer full")
	ErrInvalidPCM   = errors.New("realtime: PCM16 audio has an odd byte count")
)

type Talker interface {
	Capabilities() Capabilities
	Start(context.Context, Config) (Session, error)
}

type Session interface {
	ID() string
	// SendAudio uses InputRate. Adapters must bound I/O by the session context
	// and a write deadline; there is no provider acknowledgement per frame.
	SendAudio(pcm []byte) error
	Events() <-chan Event
	Commentary(ctx context.Context, delegationID, text string) error
	Note(ctx context.Context, delegationID, text string) error
	Instruct(ctx context.Context, text string) error
	SetMuted(ctx context.Context, muted bool) error
	// A nil error confirms provider closure; cancellation/backpressure must
	// not be mistaken for that confirmation. Close is idempotent and bounded.
	Close(context.Context) (Closed, error)
}

// DelegationCompleter is optional for talkers with streaming function responses.
// A completion is quiet and does not assert that the underlying action stopped.
type DelegationCompleter interface {
	CompleteDelegation(context.Context, string) error
}
