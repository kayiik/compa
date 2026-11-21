package fake

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/kayiik/compa/pkg/realtime"
)

func TestScriptReplaysTranscriptsDelegationAudioUsageAndClose(t *testing.T) {
	audio := []byte{1, 0, 2, 0}
	script := []realtime.Event{
		realtime.Transcript{Speaker: realtime.SpeakerUser, Text: "check the file", StartMs: 0, EndMs: 1000},
		realtime.Delegation{ID: "d1", OffsetMs: 1000},
		realtime.Transcript{Speaker: realtime.SpeakerAssistant, Text: "I'll check.", StartMs: 1000, EndMs: 1500},
		realtime.Audio{PCM: audio}, realtime.Interrupted{}, realtime.Usage{Seconds: 2},
		realtime.Closed{Reason: "remote_hangup"},
	}
	talker := New(script...)
	audio[0] = 99 // the fake must not borrow a caller's mutable audio
	session, err := talker.Start(context.Background(), realtime.Config{Model: "fake"})
	if err != nil {
		t.Fatal(err)
	}
	var events []realtime.Event
	for event := range session.Events() {
		events = append(events, event)
	}
	if len(events) != len(script)+1 {
		t.Fatalf("events = %+v", events)
	}
	if started, ok := events[0].(realtime.Started); !ok || started.SessionID != session.ID() {
		t.Fatalf("start = %+v", events[0])
	}
	if delegation := events[2].(realtime.Delegation); delegation.ID != "d1" || delegation.Text != "" {
		t.Fatalf("delegation = %+v", delegation)
	}
	if got := events[4].(realtime.Audio).PCM; !reflect.DeepEqual(got, []byte{1, 0, 2, 0}) {
		t.Fatalf("borrowed audio changed: %v", got)
	}
	end, err := session.Close(context.Background())
	if err != nil || end.Reason != "remote_hangup" || end.Usage.Seconds != 2 {
		t.Fatalf("close = %+v, %v", end, err)
	}
}

func TestAppendsKeepDelegationIDsAndAudioMuteDoesNotStopWork(t *testing.T) {
	talker := New()
	cfg := realtime.Config{Model: "fake", History: []realtime.Message{{Role: "user", Text: "earlier"}}}
	session, err := talker.Start(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close(context.Background())
	s := talker.Sessions()[0]
	cfg.History[0].Text = "changed"
	ctx := context.Background()
	if err := session.Commentary(ctx, "d1", "Result: ready"); err != nil {
		t.Fatal(err)
	}
	if err := session.Note(ctx, "d1", "Progress: working"); err != nil {
		t.Fatal(err)
	}
	if err := session.Instruct(ctx, "Use the owner's language"); err != nil {
		t.Fatal(err)
	}
	pcm := []byte{1, 0}
	if err := session.SendAudio(pcm); err != nil {
		t.Fatal(err)
	}
	pcm[0] = 99
	if err := session.SetMuted(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := session.SendAudio([]byte{2, 0}); err != nil {
		t.Fatal(err)
	}
	if err := session.Note(ctx, "d2", "Muted does not cancel delegated work"); err != nil {
		t.Fatal(err)
	}
	if err := session.SetMuted(ctx, false); err != nil {
		t.Fatal(err)
	}
	if err := session.SendAudio([]byte{3, 0}); err != nil {
		t.Fatal(err)
	}
	want := []Command{{Kind: "commentary", DelegationID: "d1", Text: "Result: ready"},
		{Kind: "note", DelegationID: "d1", Text: "Progress: working"}, {Kind: "instruction", Text: "Use the owner's language"},
		{Kind: "mute", Muted: true}, {Kind: "note", DelegationID: "d2", Text: "Muted does not cancel delegated work"}, {Kind: "mute"}}
	if !reflect.DeepEqual(s.Commands(), want) {
		t.Fatalf("commands = %+v", s.Commands())
	}
	if !reflect.DeepEqual(s.Audio(), [][]byte{{1, 0}, {3, 0}}) {
		t.Fatalf("audio = %v", s.Audio())
	}
	if s.Config().History[0].Text != "earlier" || s.Config().Store {
		t.Fatal("config was borrowed or storage enabled")
	}
	if err := session.SendAudio([]byte{1}); !errors.Is(err, realtime.ErrInvalidPCM) {
		t.Fatalf("odd audio: %v", err)
	}
}

func TestCancellationAndBackpressureAreNotCloseConfirmation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	talker := New()
	session, err := talker.Start(ctx, realtime.Config{Model: "fake"})
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	done := make(chan struct{})
	go func() {
		for range session.Events() {
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("parent cancellation did not close the fake")
	}
	if _, err := session.Close(context.Background()); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation claimed confirmation: %v", err)
	}
	if err := session.Note(context.Background(), "d1", "late"); !errors.Is(err, realtime.ErrClosed) {
		t.Fatalf("late note = %v", err)
	}

	talker = New()
	if _, err := talker.Start(context.Background(), realtime.Config{Model: "fake"}); err != nil {
		t.Fatal(err)
	}
	s := talker.Sessions()[0]
	for len(s.events) < cap(s.events) {
		if err := s.Emit(context.Background(), realtime.Interrupted{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Emit(context.Background(), realtime.Interrupted{}); !errors.Is(err, realtime.ErrBackpressure) {
		t.Fatalf("full buffer = %v", err)
	}
	if _, err := s.Close(context.Background()); !errors.Is(err, realtime.ErrBackpressure) {
		t.Fatalf("full buffer claimed close confirmation: %v", err)
	}
}

func TestStartChecksConfigCapabilitiesAndInjectedFailure(t *testing.T) {
	talker := New()
	if _, err := talker.Start(context.Background(), realtime.Config{}); err == nil {
		t.Fatal("empty model accepted")
	}
	talker.Caps.InputRate = 0
	if _, err := talker.Start(context.Background(), realtime.Config{Model: "fake"}); err == nil {
		t.Fatal("invalid capabilities accepted")
	}
	talker = New()
	talker.StartError = realtime.Error{Code: "quota", Message: "fixture quota exhausted", Fatal: true}
	if _, err := talker.Start(context.Background(), realtime.Config{Model: "fake"}); err == nil {
		t.Fatal("injected failure ignored")
	}
}

func TestPointerEventsAreNormalizedAndDoNotBorrowAudio(t *testing.T) {
	talker := New()
	if _, err := talker.Start(context.Background(), realtime.Config{Model: "fake"}); err != nil {
		t.Fatal(err)
	}
	s := talker.Sessions()[0]
	audio := &realtime.Audio{PCM: []byte{1, 0}}
	if err := s.Emit(context.Background(), audio); err != nil {
		t.Fatal(err)
	}
	audio.PCM[0] = 99
	if err := s.Emit(context.Background(), &realtime.Closed{Reason: "close_requested"}); err != nil {
		t.Fatal(err)
	}
	<-s.Events() // Started
	if event := <-s.Events(); event.(realtime.Audio).PCM[0] != 1 {
		t.Fatal("pointer event borrowed audio")
	}
	if _, ok := (<-s.Events()).(realtime.Closed); !ok {
		t.Fatal("pointer close was not terminal")
	}
	if _, open := <-s.Events(); open {
		t.Fatal("events remained open after terminal close")
	}
}
