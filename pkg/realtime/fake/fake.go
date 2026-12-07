// Package fake provides a deterministic, in-memory talker for unit tests and
// isolated UAT. It opens no network connection and reads no provider key.
package fake

import (
	"context"
	"crypto/rand"
	"errors"
	"sync"

	"github.com/kayiik/compa/pkg/realtime"
)

type Command struct {
	Kind, DelegationID, Text string
	Muted                    bool
}

type Talker struct {
	Caps       realtime.Capabilities
	Script     []realtime.Event
	StartError error
	mu         sync.Mutex
	sessions   []*Session
}

func New(script ...realtime.Event) *Talker {
	copy := make([]realtime.Event, len(script))
	for i, event := range script {
		copy[i] = cloneEvent(event)
	}
	return &Talker{Caps: realtime.Capabilities{InputRate: realtime.Rate24k, OutputRate: realtime.Rate24k,
		Delegation: realtime.DelegationNative, MaxAppendTokens: 500, SignalsInterruption: true}, Script: copy}
}

func (t *Talker) Capabilities() realtime.Capabilities { return t.Caps }

func (t *Talker) Start(ctx context.Context, cfg realtime.Config) (realtime.Session, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if err := t.Caps.Validate(); err != nil {
		return nil, err
	}
	if t.StartError != nil {
		return nil, t.StartError
	}
	cfg.History = append([]realtime.Message(nil), cfg.History...)
	s := &Session{id: "fake-" + rand.Text(), config: cfg, events: make(chan realtime.Event, len(t.Script)+65)}
	s.events <- realtime.Started{SessionID: s.id}
	for _, event := range t.Script {
		if err := s.Emit(ctx, event); err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	if !s.closed {
		s.stopParent = context.AfterFunc(ctx, func() { s.finish(realtime.Closed{Reason: "context_canceled"}, ctx.Err()) })
	}
	s.mu.Unlock()
	t.mu.Lock()
	t.sessions = append(t.sessions, s)
	t.mu.Unlock()
	return s, nil
}

func (t *Talker) Sessions() []*Session {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]*Session(nil), t.sessions...)
}

type Session struct {
	mu            sync.Mutex
	id            string
	config        realtime.Config
	events        chan realtime.Event
	closed, muted bool
	end           realtime.Closed
	closeError    error
	stopParent    func() bool
	commands      []Command
	audio         [][]byte
	usage         realtime.Usage
}

func (s *Session) ID() string                    { return s.id }
func (s *Session) Events() <-chan realtime.Event { return s.events }

func (s *Session) Config() realtime.Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg := s.config
	cfg.History = append([]realtime.Message(nil), cfg.History...)
	return cfg
}

func (s *Session) Commands() []Command {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Command(nil), s.commands...)
}

func (s *Session) Audio() [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	copy := make([][]byte, len(s.audio))
	for i, frame := range s.audio {
		copy[i] = append([]byte(nil), frame...)
	}
	return copy
}

func (s *Session) SendAudio(pcm []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return realtime.ErrClosed
	}
	if len(pcm)%2 != 0 {
		return realtime.ErrInvalidPCM
	}
	if !s.muted && len(pcm) != 0 {
		s.audio = append(s.audio, append([]byte(nil), pcm...))
	}
	return nil
}

func (s *Session) record(ctx context.Context, command Command) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return realtime.ErrClosed
	}
	if command.Kind == "mute" {
		s.muted = command.Muted
	}
	s.commands = append(s.commands, command)
	return nil
}

func (s *Session) Commentary(ctx context.Context, id, text string) error {
	return s.record(ctx, Command{Kind: "commentary", DelegationID: id, Text: text})
}
func (s *Session) Note(ctx context.Context, id, text string) error {
	return s.record(ctx, Command{Kind: "note", DelegationID: id, Text: text})
}
func (s *Session) Instruct(ctx context.Context, text string) error {
	return s.record(ctx, Command{Kind: "instruction", Text: text})
}
func (s *Session) SetMuted(ctx context.Context, muted bool) error {
	return s.record(ctx, Command{Kind: "mute", Muted: muted})
}

// Emit lets bridge/transport tests inject a provider event at a known point.
// Backpressure is explicit and never waits on an absent consumer.
func (s *Session) Emit(ctx context.Context, event realtime.Event) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	event = cloneEvent(event)
	if event == nil {
		return errors.New("fake realtime: nil event")
	}
	if end, ok := event.(realtime.Closed); ok {
		return s.finish(end, nil)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return realtime.ErrClosed
	}
	select {
	case s.events <- event:
		if usage, ok := event.(realtime.Usage); ok {
			s.usage = usage
		}
		return nil
	default:
		return realtime.ErrBackpressure
	}
}

func (s *Session) Close(ctx context.Context) (realtime.Closed, error) {
	end := realtime.Closed{Reason: "close_requested"}
	err := ctx.Err()
	if err != nil {
		end.Reason = "close_unconfirmed"
	}
	_ = s.finish(end, err)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.end, s.closeError
}

func (s *Session) finish(end realtime.Closed, cause error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return s.closeError
	}
	s.closed = true
	if s.stopParent != nil {
		s.stopParent()
	}
	if end.Usage.Seconds == 0 {
		end.Usage = s.usage
	}
	s.end, s.closeError = end, cause
	select {
	case s.events <- end:
	default:
		if s.closeError == nil {
			s.closeError = realtime.ErrBackpressure
		}
	}
	close(s.events)
	return s.closeError
}

func cloneEvent(event realtime.Event) realtime.Event {
	switch value := event.(type) {
	case *realtime.Started:
		if value == nil {
			return nil
		}
		return *value
	case *realtime.Transcript:
		if value == nil {
			return nil
		}
		return *value
	case *realtime.Audio:
		if value == nil {
			return nil
		}
		return realtime.Audio{PCM: append([]byte(nil), value.PCM...)}
	case *realtime.Interrupted:
		if value == nil {
			return nil
		}
		return *value
	case *realtime.Delegation:
		if value == nil {
			return nil
		}
		return *value
	case *realtime.Usage:
		if value == nil {
			return nil
		}
		return *value
	case *realtime.TokenUsage:
		if value == nil {
			return nil
		}
		return *value
	case *realtime.Error:
		if value == nil {
			return nil
		}
		return *value
	case *realtime.Closed:
		if value == nil {
			return nil
		}
		return *value
	}
	if audio, ok := event.(realtime.Audio); ok {
		audio.PCM = append([]byte(nil), audio.PCM...)
		return audio
	}
	return event
}

var _ realtime.Talker = (*Talker)(nil)
var _ realtime.Session = (*Session)(nil)
