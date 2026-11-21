package voicecall

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/config"
	"github.com/kayiik/compa/pkg/realtime"
	"github.com/kayiik/compa/pkg/realtime/fake"
	"github.com/kayiik/compa/pkg/session"
	"github.com/kayiik/compa/pkg/session/callrecord"
)

type testRuntimeFeed struct{ bad atomic.Bool }

func (*testRuntimeFeed) Close() error    { return nil }
func (f *testRuntimeFeed) Healthy() bool { return !f.bad.Load() }

func TestServiceConsumesLateTranscriptsWhileDelegationWaitsAndEndsWithoutStoppingWork(t *testing.T) {
	t.Setenv(config.EnvHome, t.TempDir())
	talker := fake.New()
	cfg := config.DefaultConfig()
	cfg.Voice.Call.Target = "voice/gpt-live-1"
	inputs := make(chan bus.InboundMessage, 8)
	feed := &testRuntimeFeed{}
	var notices atomic.Int32
	manager, err := NewService(ServiceOptions{
		Config: func() (*config.Config, error) { return cfg, nil },
		Resolve: func(bus.InboundContext) (SessionSeed, error) {
			return SessionSeed{SessionKey: session.BuildOpaqueSessionKey("service-test")}, nil
		},
		Target: func(context.Context, *config.Config) (TalkerTarget, error) {
			return TalkerTarget{Talker: talker, Config: realtime.Config{Model: "fake"}, Provider: "fake", Model: "fake"}, nil
		},
		Publish:   func(_ context.Context, input bus.InboundMessage) error { inputs <- input; return nil },
		Subscribe: func(context.Context, string, func(ReasonerEvent) error) (RuntimeFeed, error) { return feed, nil },
		Notice:    func(context.Context, bus.InboundContext, string) error { notices.Add(1); return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := Start{SessionID: "s1", Owner: bus.InboundContext{Channel: "web", ChatID: "web:s1", ChatType: "direct", SenderID: "web-user", SenderIsOwner: true}}
	stream, err := manager.Open(ctx, start)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Open(ctx, start); !errors.Is(err, ErrBusy) {
		t.Fatal("concurrent call admitted")
	}
	provider := talker.Sessions()[0]
	if err := provider.Emit(ctx, realtime.Delegation{ID: "d1", OffsetMs: 1000}); err != nil {
		t.Fatal(err)
	}
	// Cross a service tick while reconstruction is waiting. A synchronous
	// tick/usage update on the provider reader would lose this late fragment.
	timer := time.NewTimer(150 * time.Millisecond)
	defer timer.Stop()
	<-timer.C
	for _, event := range []realtime.Event{realtime.Usage{Seconds: 0.1}, realtime.Transcript{Speaker: realtime.SpeakerUser, Text: "check the plan", StartMs: 100, EndMs: 900}, realtime.Transcript{Speaker: realtime.SpeakerUser, Text: "next", StartMs: 1000, EndMs: 1100}} {
		if err := provider.Emit(ctx, event); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case input := <-inputs:
		if input.Content != "check the plan" {
			t.Fatalf("late reconstruction: %q", input.Content)
		}
	case <-ctx.Done():
		t.Fatal("delegation blocked transcript intake")
	}
	if err := stream.SendAudio(make([]byte, 960)); err != nil {
		t.Fatal(err)
	}
	if err := stream.Mute(true); err != nil {
		t.Fatal(err)
	}
	if err := provider.Emit(ctx, realtime.Interrupted{}); err != nil {
		t.Fatal(err)
	}
	seenFlush := false
	for !seenFlush {
		select {
		case frame := <-stream.Events():
			seenFlush = frame.Type == "call.flush"
		case <-ctx.Done():
			t.Fatal("interruption did not flush")
		}
	}
	_ = stream.Close("owner")
	select {
	case <-stream.Done():
	case <-ctx.Done():
		t.Fatal("stream workers did not exit")
	}
	var ended *Ended
	for frame := range stream.Events() {
		if frame.Type == "call.ended" {
			value := frame.Payload.(Ended)
			ended = &value
		}
	}
	if ended == nil || !ended.Confirmed || notices.Load() != 1 {
		t.Fatalf("terminal/notice missing: %+v", ended)
	}
	select {
	case input := <-inputs:
		t.Fatalf("ending the call published an extra task/Stop: %+v", input)
	default:
	}
	// The released key can be used for a new call; there is no stale registry lease.
	second, err := manager.Open(ctx, start)
	if err != nil {
		t.Fatal(err)
	}
	_ = second.Close("owner")
	select {
	case <-second.Done():
	case <-ctx.Done():
		t.Fatal("replacement call did not end")
	}
}

func TestPacingQueueBoundsLeadAndDropsAllAudioOnInterruption(t *testing.T) {
	var queue PacingQueue
	if err := queue.Push(make([]byte, pcmBytesPerSecond)); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(100, 0)
	for range 100 {
		for queue.Next(now) != nil {
			if lead := queue.Lead(now); lead > 150*time.Millisecond {
				t.Fatalf("pacing lead=%s", lead)
			}
		}
		now = now.Add(10 * time.Millisecond)
	}
	queue.Flush()
	if queue.Next(now) != nil || queue.Lead(now) != 0 {
		t.Fatal("flush retained stale output")
	}
	if err := queue.Push(make([]byte, maxPacedAudio+2)); err == nil {
		t.Fatal("unbounded output queue accepted")
	}
}

func TestServiceSafeErrorsNeverExposeProviderMessages(t *testing.T) {
	for _, err := range []error{errors.New("Bearer secret https://private"), realtime.Error{Code: "auth", Message: "Bearer secret"}, &realtime.Error{Code: "quota", Message: "key secret"}} {
		safe := SafeError(err)
		if safe.Code == "" || safe.Message == "" || safe.Message == err.Error() {
			t.Fatalf("unsafe provider error: %+v", safe)
		}
	}
}

func TestServiceArchivesCaptionsAndFencesDeletionDuringAnActiveCall(t *testing.T) {
	t.Setenv(config.EnvHome, t.TempDir())
	store := &callrecord.Store{Dir: t.TempDir()}
	cfg := config.DefaultConfig()
	cfg.Voice.Call.Target = "fake/gpt-live-1"
	talker := fake.New()
	manager, err := NewService(ServiceOptions{
		Config: func() (*config.Config, error) { return cfg, nil },
		Resolve: func(owner bus.InboundContext) (SessionSeed, error) {
			return SessionSeed{SessionKey: session.BuildOpaqueSessionKey(owner.ChatID), CallRecords: store}, nil
		},
		Target: func(context.Context, *config.Config) (TalkerTarget, error) {
			return TalkerTarget{Talker: talker, Config: realtime.Config{Model: "fake"}}, nil
		},
		Publish: func(context.Context, bus.InboundMessage) error { return nil },
		Subscribe: func(context.Context, string, func(ReasonerEvent) error) (RuntimeFeed, error) {
			return &testRuntimeFeed{}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, id := range []string{"kept", "deleted"} {
		stream, err := manager.Open(ctx, Start{SessionID: id, Owner: bus.InboundContext{Channel: "web", ChatID: "web:" + id, SenderID: "web-user", SenderIsOwner: true}})
		if err != nil {
			t.Fatal(err)
		}
		provider := talker.Sessions()[len(talker.Sessions())-1]
		if err := provider.Emit(ctx, realtime.Transcript{Speaker: realtime.SpeakerUser, Text: "Private call caption", StartMs: 0, EndMs: 100}); err != nil {
			t.Fatal(err)
		}
		seen := false
		for !seen {
			select {
			case frame := <-stream.Events():
				seen = frame.Type == "call.caption"
			case <-ctx.Done():
				t.Fatal("caption not consumed")
			}
		}
		if id == "deleted" {
			if err := store.DeleteSession(id); err != nil {
				t.Fatal(err)
			}
		}
		_ = stream.Close("owner")
		select {
		case <-stream.Done():
		case <-ctx.Done():
			t.Fatal("archive close did not finish")
		}
	}
	records, err := store.Load("kept")
	if err != nil || len(records) != 1 || records[0].Captions[0].Text != "Private call caption" {
		t.Fatalf("archive: %+v %v", records, err)
	}
	if store.HasSession("deleted") {
		t.Fatal("late close recreated a deleted transcript")
	}
}
