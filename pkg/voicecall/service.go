package voicecall

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/config"
	"github.com/kayiik/compa/pkg/providers"
	"github.com/kayiik/compa/pkg/realtime"
	"github.com/kayiik/compa/pkg/realtime/pcm"
	"github.com/kayiik/compa/pkg/session/callrecord"
)

// Frame contains only the public call protocol. PCM is always 24kHz mono PCM16.
type Frame struct {
	Type    string
	Payload any
	PCM     []byte
}

type Start struct {
	SessionID string
	Owner     bus.InboundContext
	Language  string
}

type Stream interface {
	Events() <-chan Frame
	Done() <-chan struct{}
	SendAudio([]byte) error
	Mute(bool) error
	StopTask(string) error
	Close(string) error
}

type Service interface {
	Open(context.Context, Start) (Stream, error)
	Test(context.Context) error
}

type SessionSeed struct {
	SessionKey, AgentName string
	History               []providers.Message
	CallRecords           *callrecord.Store
}

type TalkerTarget struct {
	Talker          realtime.Talker
	Config          realtime.Config
	Provider, Model string
}

type RuntimeFeed interface {
	Close() error
	Healthy() bool // lost runtime events must end the call, not invent an outcome
}

type ServiceOptions struct {
	Config    func() (*config.Config, error)
	Resolve   func(bus.InboundContext) (SessionSeed, error)
	Target    func(context.Context, *config.Config) (TalkerTarget, error)
	Publish   func(context.Context, bus.InboundMessage) error
	Subscribe func(context.Context, string, func(ReasonerEvent) error) (RuntimeFeed, error)
	Notice    func(context.Context, bus.InboundContext, string) error
}

type ServiceError struct{ Code, Message, Fallback string }

func (e *ServiceError) Error() string { return e.Message }

func (e *ServiceError) Is(target error) bool {
	other, ok := target.(*ServiceError)
	return ok && e.Code == other.Code
}

var ErrBusy = &ServiceError{Code: "busy", Message: "A call is already running for this session."}

// SafeError discards arbitrary provider text; this is also the browser/API error
// boundary. Causes may contain endpoints, headers and credential values.
func SafeError(err error) *ServiceError {
	var safe *ServiceError
	if errors.As(err, &safe) {
		return safe
	}
	var pointer *realtime.Error
	var value realtime.Error
	code := "provider"
	if errors.As(err, &pointer) && pointer != nil {
		code = failureCode(pointer.Code)
	} else if errors.As(err, &value) {
		code = failureCode(value.Code)
	} else if errors.Is(err, context.DeadlineExceeded) {
		code = "network"
	}
	end := StartFailure(config.VoiceCallConfig{}, code)
	return &ServiceError{Code: code, Message: end.Message}
}

type Manager struct {
	options ServiceOptions
	mu      sync.Mutex
	active  map[string]struct{}
}

func NewService(options ServiceOptions) (*Manager, error) {
	if options.Config == nil || options.Resolve == nil || options.Publish == nil || options.Subscribe == nil {
		return nil, errors.New("voice call: config, session resolver, publisher and event feed are required")
	}
	return &Manager{options: options, active: make(map[string]struct{})}, nil
}

func (m *Manager) target(ctx context.Context, cfg *config.Config) (TalkerTarget, error) {
	if strings.TrimSpace(cfg.Voice.Call.Target) == "" || m.options.Target == nil {
		return TalkerTarget{}, &ServiceError{Code: "not_configured", Message: "A voice-call provider is not configured."}
	}
	target, err := m.options.Target(ctx, cfg)
	if err != nil {
		return TalkerTarget{}, SafeError(err)
	}
	if target.Talker == nil {
		return TalkerTarget{}, SafeError(errors.New("missing talker"))
	}
	if err := target.Talker.Capabilities().Validate(); err != nil {
		return TalkerTarget{}, SafeError(err)
	}
	return target, nil
}

func (m *Manager) Open(parent context.Context, start Start) (_ Stream, openErr error) {
	if !start.Owner.SenderIsOwner || start.Owner.Channel == "" || start.Owner.ChatID == "" || start.Owner.SenderID == "" {
		return nil, &ServiceError{Code: "forbidden", Message: "Only the authenticated owner may start a call."}
	}
	cfg, err := m.options.Config()
	if err != nil || cfg == nil {
		return nil, SafeError(err)
	}
	copy := *cfg
	cfg = &copy
	defer func() {
		if openErr == nil {
			return
		}
		safe := *SafeError(openErr)
		if safe.Code != "busy" && safe.Code != "forbidden" {
			safe.Fallback = cfg.Voice.Call.EffectiveFallback()
		}
		openErr = &safe
	}()
	if start.Language != "" {
		cfg.Voice.Call.Language = strings.TrimSpace(start.Language)
	}
	if err := cfg.Voice.Call.Validate(); err != nil {
		return nil, &ServiceError{Code: "provider", Message: "The voice-call configuration is invalid."}
	}
	seed, err := m.options.Resolve(start.Owner)
	if err != nil {
		return nil, SafeError(err)
	}
	if seed.CallRecords != nil {
		if err := seed.CallRecords.Begin(start.SessionID); err != nil {
			return nil, &ServiceError{Code: "provider", Message: "The call session is unavailable or could not be stored."}
		}
	}
	m.mu.Lock()
	if _, busy := m.active[seed.SessionKey]; busy {
		m.mu.Unlock()
		return nil, ErrBusy
	}
	m.active[seed.SessionKey] = struct{}{}
	m.mu.Unlock()
	release := func() { m.mu.Lock(); delete(m.active, seed.SessionKey); m.mu.Unlock() }
	ctx, cancel := context.WithCancel(parent)
	target, err := m.target(ctx, cfg)
	if err != nil {
		cancel()
		release()
		return nil, err
	}
	target.Config.Instructions = TalkerInstructions(cfg, PromptOptions{AgentName: seed.AgentName, Language: cfg.Voice.Call.Language})
	target.Config.History, target.Config.Store = HistorySeed(cfg, seed.History, false), false
	target.Config.Language, target.Config.Voice = cfg.Voice.Call.Language, cfg.Voice.Call.Voice
	session, err := target.Talker.Start(ctx, target.Config)
	if err != nil || session == nil {
		cancel()
		release()
		return nil, SafeError(err)
	}
	workCtx, stopWork := context.WithCancel(ctx)
	s := &callStream{ctx: ctx, cancel: cancel, workCtx: workCtx, stopWork: stopWork, provider: session,
		out: make(chan Frame, 64), work: make(chan callWork, 64), audio: make(chan []byte, 16),
		end: make(chan string, 1), completed: make(chan Ended, 1), done: make(chan struct{}), manager: m, start: start, release: release}
	s.records = seed.CallRecords
	s.providerName, s.modelName = target.Provider, target.Model
	s.outputRate = target.Talker.Capabilities().OutputRate
	s.input, _ = pcm.New(realtime.Rate24k, target.Talker.Capabilities().InputRate)
	s.output, _ = pcm.New(target.Talker.Capabilities().OutputRate, realtime.Rate24k)
	s.bridge, err = New(Options{SessionKey: seed.SessionKey, Owner: start.Owner, Talker: session, Config: cfg,
		AppendLimit: target.Talker.Capabilities().MaxAppendTokens, Publish: m.options.Publish,
		OnTask: func(task Task) error { return s.emit(Frame{Type: "call.task", Payload: task}) }})
	if err == nil {
		s.feed, err = m.options.Subscribe(workCtx, seed.SessionKey, func(event ReasonerEvent) error {
			return s.enqueue(callWork{event: &event})
		})
	}
	if err == nil && s.feed == nil {
		err = errors.New("voice call: runtime feed is missing")
	}
	if err != nil {
		stopWork()
		closeCtx, closeCancel := context.WithTimeout(context.WithoutCancel(ctx), closeTimeout)
		_, _ = session.Close(closeCtx)
		closeCancel()
		cancel()
		release()
		return nil, SafeError(err)
	}
	s.out <- Frame{Type: "call.started", Payload: map[string]any{"call_id": s.bridge.ID(), "session_id": start.SessionID, "provider": target.Provider, "model": target.Model}}
	s.out <- Frame{Type: "call.state", Payload: map[string]string{"state": "listening"}}
	s.workers.Add(2)
	go s.runWork()
	go s.runAudio()
	go s.run()
	return s, nil
}

func (m *Manager) Test(parent context.Context) error {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	cfg, err := m.options.Config()
	if err != nil || cfg == nil {
		return SafeError(err)
	}
	target, err := m.target(ctx, cfg)
	if err != nil {
		return err
	}
	target.Config.Store = false
	target.Config.Voice, target.Config.Language = cfg.Voice.Call.Voice, cfg.Voice.Call.Language
	target.Config.Instructions = TalkerInstructions(cfg, PromptOptions{Language: cfg.Voice.Call.Language})
	session, err := target.Talker.Start(ctx, target.Config)
	if err != nil || session == nil {
		return SafeError(err)
	}
	if _, err := session.Close(ctx); err != nil {
		return SafeError(err)
	}
	if err := ctx.Err(); err != nil {
		return SafeError(err)
	}
	return nil
}

type callWork struct {
	delegation *realtime.Delegation
	event      *ReasonerEvent
	muted      *bool
	stop       string
	tick       bool
	usage      *realtime.Usage
	tokens     *realtime.TokenUsage
}

type callStream struct {
	ctx, workCtx            context.Context
	cancel, stopWork        context.CancelFunc
	provider                realtime.Session
	outputRate              realtime.Rate
	bridge                  *Call
	input, output           *pcm.Resampler
	feed                    RuntimeFeed
	manager                 *Manager
	start                   Start
	release                 func()
	records                 *callrecord.Store
	providerName, modelName string
	out                     chan Frame
	work                    chan callWork
	audio                   chan []byte
	end                     chan string
	completed               chan Ended
	tickPending             atomic.Bool
	done                    chan struct{}
	workers                 sync.WaitGroup
}

func (s *callStream) Events() <-chan Frame  { return s.out }
func (s *callStream) Done() <-chan struct{} { return s.done }

func (s *callStream) emit(frame Frame) error {
	select {
	case <-s.ctx.Done():
		return ErrCallEnded
	case s.out <- frame:
		return nil
	default:
		s.requestEnd("provider")
		return realtime.ErrBackpressure
	}
}

func (s *callStream) enqueue(work callWork) error {
	select {
	case <-s.workCtx.Done():
		return ErrCallEnded
	case s.work <- work:
		return nil
	default:
		s.requestEnd("provider")
		return realtime.ErrBackpressure
	}
}

func (s *callStream) requestEnd(reason string) {
	select {
	case s.end <- reason:
	default:
	}
}

func (s *callStream) SendAudio(audio []byte) error {
	if len(audio) == 0 || len(audio) > 1920 || len(audio)%2 != 0 {
		return realtime.ErrInvalidPCM
	}
	copy := append([]byte(nil), audio...)
	select {
	case <-s.workCtx.Done():
		return ErrCallEnded
	case s.audio <- copy:
		return nil
	default:
		s.requestEnd("provider")
		return realtime.ErrBackpressure
	}
}
func (s *callStream) Mute(muted bool) error    { return s.enqueue(callWork{muted: &muted}) }
func (s *callStream) StopTask(id string) error { return s.enqueue(callWork{stop: id}) }
func (s *callStream) Close(reason string) error {
	if !validEndReason(reason) {
		return errors.New("voice call: invalid close reason")
	}
	s.requestEnd(reason)
	return nil
}

func (s *callStream) runWork() {
	defer s.workers.Done()
	for {
		select {
		case <-s.workCtx.Done():
			return
		case work := <-s.work:
			if s.workCtx.Err() != nil {
				return
			}
			ctx, cancel := context.WithTimeout(s.workCtx, bridgeIOTimeout)
			var err error
			switch {
			case work.delegation != nil:
				err = s.bridge.Delegate(ctx, *work.delegation)
			case work.event != nil:
				err = s.bridge.Observe(ctx, *work.event)
			case work.muted != nil:
				err = s.provider.SetMuted(ctx, *work.muted)
				if err == nil {
					err = s.emit(Frame{Type: "call.state", Payload: map[string]any{"muted": *work.muted}})
				}
			case work.stop != "":
				err = s.bridge.StopTask(ctx, work.stop)
			case work.usage != nil:
				err = s.bridge.UpdateUsage(*work.usage)
				if err == nil {
					err = s.emit(Frame{Type: "call.usage", Payload: map[string]float64{"seconds": work.usage.Seconds}})
				}
			case work.tick:
				end, tickErr := s.bridge.Tick(s.workCtx)
				s.tickPending.Store(false)
				err = tickErr
				if end != nil {
					s.completed <- *end
					cancel()
					return
				}
			case work.tokens != nil:
				err = s.bridge.UpdateTokenUsage(*work.tokens)
				if err == nil {
					err = s.emit(Frame{Type: "call.usage", Payload: map[string]any{"unit": "tokens", "tokens": *work.tokens}})
				}
			}
			cancel()
			if errors.Is(err, ErrTaskNotActive) {
				_ = s.emit(Frame{Type: "error", Payload: map[string]string{"code": "provider", "message": "That call task is no longer active."}})
				continue
			}
			if err != nil && s.workCtx.Err() == nil {
				s.requestEnd("provider")
				return
			}
		}
	}
}

func (s *callStream) runAudio() {
	defer s.workers.Done()
	for {
		select {
		case <-s.workCtx.Done():
			return
		case audio := <-s.audio:
			if s.workCtx.Err() != nil {
				return
			}
			converted, err := s.input.Push(audio)
			if err == nil && len(converted) > 0 {
				err = s.provider.SendAudio(converted)
			}
			if err != nil {
				s.requestEnd("network")
				return
			}
		}
	}
}

func (s *callStream) run() {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	reason := "disconnected"
	var result *Ended
	providerEvents := s.provider.Events()
	running := true
	for running {
		select {
		case <-s.ctx.Done():
			running = false
		case reason = <-s.end:
			running = false
		case end := <-s.completed:
			result, running = &end, false
		case <-ticker.C:
			if !s.feed.Healthy() {
				reason, running = "provider", false
				break
			}
			if s.tickPending.CompareAndSwap(false, true) {
				if s.enqueue(callWork{tick: true}) != nil {
					reason, running = "provider", false
				}
			}
		case event, ok := <-providerEvents:
			if !ok {
				if s.bridge.ending.Load() {
					providerEvents = nil
					continue
				}
				reason, running = "network", false
				break
			}
			if err := s.providerEvent(event); err != nil {
				reason, running = failureCode(SafeError(err).Code), false
			}
		}
	}
	s.stopWork()
	if result == nil {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), closeTimeout)
		end, _ := s.bridge.End(ctx, reason)
		cancel()
		result = &end
	}
	s.cancel()
	_ = s.feed.Close()
	s.workers.Wait()
	if s.records != nil {
		if err := s.records.Save(s.bridge.record(s.start.SessionID, s.providerName, s.modelName, *result)); err != nil && !errors.Is(err, os.ErrNotExist) {
			result.RecordFailed = true
		}
	}
	// No producers remain. Clear queued audio/metadata so the terminal frame
	// cannot be hidden behind stale speech or a full queue on disconnection.
	draining := true
	for draining {
		select {
		case <-s.out:
		default:
			draining = false
		}
	}
	if result.ErrorCode != "" {
		s.out <- Frame{Type: "error", Payload: map[string]string{"code": result.ErrorCode, "message": result.Message}}
	}
	s.out <- Frame{Type: "call.ended", Payload: *result}
	if notice := s.manager.options.Notice; notice != nil {
		ctx, cancel := context.WithTimeout(context.Background(), bridgeIOTimeout)
		_ = notice(ctx, s.start.Owner, result.Message)
		cancel()
	}
	s.release()
	close(s.out)
	close(s.done)
}

func (s *callStream) providerEvent(event realtime.Event) error {
	switch value := event.(type) {
	case realtime.Started:
		return nil
	case realtime.Transcript:
		if err := s.bridge.AddTranscript(value); err != nil {
			if errors.Is(err, ErrCallEnded) {
				return nil
			}
			return err
		}
		return s.emit(Frame{Type: "call.caption", Payload: map[string]any{"speaker": value.Speaker, "text": value.Text, "start_ms": value.StartMs, "end_ms": value.EndMs}})
	case realtime.Audio:
		if len(value.PCM) > 192000 || len(value.PCM)%2 != 0 {
			return realtime.ErrInvalidPCM
		}
		audio, err := s.output.Push(value.PCM)
		if err != nil || len(audio) == 0 {
			return err
		}
		return s.emit(Frame{Type: "audio", PCM: audio})
	case realtime.Interrupted:
		s.output, _ = pcm.New(s.outputRate, realtime.Rate24k)
		return s.emit(Frame{Type: "call.flush"})
	case realtime.Delegation:
		return s.enqueue(callWork{delegation: &value})
	case realtime.Usage:
		return s.enqueue(callWork{usage: &value})
	case realtime.TokenUsage:
		return s.enqueue(callWork{tokens: &value})
	case realtime.Error:
		if value.Fatal {
			return value
		}
		return nil
	case realtime.Closed:
		if s.bridge.ending.Load() {
			return nil
		}
		return realtime.Error{Code: "provider", Fatal: true}
	default:
		return errors.New("voice call: unsupported provider event")
	}
}
