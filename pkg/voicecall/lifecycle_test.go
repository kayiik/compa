package voicecall

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kayiik/compa/pkg/config"
	runtimeevents "github.com/kayiik/compa/pkg/events"
	"github.com/kayiik/compa/pkg/realtime"
)

type closingSession struct {
	realtime.Session
	close func(context.Context) (realtime.Closed, error)
}

func (s closingSession) Close(ctx context.Context) (realtime.Closed, error) { return s.close(ctx) }

func lifecycleHarness(t *testing.T, settings config.VoiceCallConfig, closeFunc func(context.Context) (realtime.Closed, error)) *bridgeHarness {
	t.Helper()
	return newBridgeHarness(t, func(options *Options) {
		options.Config = &config.Config{Voice: config.VoiceConfig{Call: settings}}
		if closeFunc != nil {
			options.Talker = closingSession{Session: options.Talker, close: closeFunc}
		}
	})
}

func TestLifecycleIdleResetsOnlyForOwnerSpeechAndTaskActivity(t *testing.T) {
	h := lifecycleHarness(t, config.VoiceCallConfig{IdleSeconds: 10}, nil)
	tick := func(want string) {
		t.Helper()
		end, err := h.call.Tick(context.Background())
		if err != nil || (end == nil) != (want == "") || end != nil && end.Reason != want {
			t.Fatalf("idle tick: %+v, %v, want %q", end, err, want)
		}
	}
	h.now = h.now.Add(9 * time.Second)
	if err := h.call.AddTranscript(realtime.Transcript{Speaker: realtime.SpeakerUser, Text: "Hello", StartMs: 1, EndMs: 2}); err != nil {
		t.Fatal(err)
	}
	h.now = h.now.Add(9 * time.Second)
	tick("")
	if err := h.call.AddTranscript(realtime.Transcript{Speaker: realtime.SpeakerAssistant, Text: "Still here", StartMs: 2, EndMs: 3}); err != nil {
		t.Fatal(err)
	}
	h.now = h.now.Add(time.Second)
	tick("idle") // assistant speech and empty/audio frames must not keep billing alive
	if err := h.call.Delegate(context.Background(), realtime.Delegation{ID: "late", Text: "do not run"}); !errors.Is(err, ErrCallEnded) {
		t.Fatal("ended call accepted delegated work")
	}
}

func TestLifecycleActiveAndWaitingTasksPreventIdleButNotMaximum(t *testing.T) {
	h := lifecycleHarness(t, config.VoiceCallConfig{IdleSeconds: 1, MaxMinutes: 1}, nil)
	h.start(t)
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindApprovalRequested, PromptID: "a1", Tool: "write_file"})
	h.now = h.now.Add(59 * time.Second)
	if end, err := h.call.Tick(context.Background()); end != nil || err != nil {
		t.Fatalf("approval wait was treated as idle: %+v %v", end, err)
	}
	h.now = h.now.Add(time.Second)
	end, err := h.call.Tick(context.Background())
	if err != nil || end == nil || end.Reason != "max_length" || !end.Confirmed || end.DurationSeconds != 60 {
		t.Fatalf("maximum: %+v %v", end, err)
	}
	if h.call.Tasks()[0].Status != TaskWaitingApproval || len(h.inputs) != 1 {
		t.Fatal("ending the call stopped or relabelled its independent task")
	}
}

func TestLifecycleCompletedWorkRestartsTheIdleWindow(t *testing.T) {
	h := lifecycleHarness(t, config.VoiceCallConfig{IdleSeconds: 10}, nil)
	h.start(t)
	h.now = h.now.Add(time.Minute)
	h.observe(t, ReasonerEvent{Kind: runtimeevents.KindAgentTurnEnd, MessageIDs: []string{h.inputs[0].MessageID}, Status: "completed", Content: "Ready"})
	if end, err := h.call.Tick(context.Background()); err != nil || end != nil {
		t.Fatalf("completion inherited an expired idle window: %+v %v", end, err)
	}
	h.now = h.now.Add(10 * time.Second)
	if end, err := h.call.Tick(context.Background()); err != nil || end == nil || end.Reason != "idle" {
		t.Fatalf("completion idle timeout: %+v %v", end, err)
	}
}

func TestLifecycleCloseIsBoundedIdempotentAndUsesConfirmedFinalUsage(t *testing.T) {
	var closes atomic.Int32
	h := lifecycleHarness(t, config.VoiceCallConfig{}, func(ctx context.Context) (realtime.Closed, error) {
		closes.Add(1)
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 15*time.Second || time.Until(deadline) <= 0 {
			t.Error("close has no <=15-second deadline")
		}
		return realtime.Closed{Reason: "private provider text", Usage: realtime.Usage{Seconds: 4.5}}, nil
	})
	if err := h.call.UpdateUsage(realtime.Usage{Seconds: 3}); err != nil {
		t.Fatal(err)
	}
	h.now = h.now.Add(7 * time.Second)
	first, err := h.call.End(context.Background(), "owner")
	second, secondErr := h.call.End(context.Background(), "owner")
	if err != nil || secondErr != nil || first != second || !first.Confirmed || first.DurationSeconds != 7 || first.UsageSeconds != 4.5 || closes.Load() != 1 || strings.Contains(first.Message, "private") {
		t.Fatalf("close snapshot: %+v / %+v, %v %v", first, second, err, secondErr)
	}
}

func TestLifecycleUnconfirmedCloseAndFailureFallbackAreTruthful(t *testing.T) {
	for _, fallback := range []string{config.VoiceCallFallbackHandsFree, config.VoiceCallFallbackNone} {
		h := lifecycleHarness(t, config.VoiceCallConfig{Fallback: fallback}, func(context.Context) (realtime.Closed, error) {
			return realtime.Closed{}, context.DeadlineExceeded
		})
		h.start(t)
		end, err := h.call.Fail(context.Background(), realtime.Error{Code: "auth", Message: "Bearer secret https://private.example", Fatal: true})
		if !errors.Is(err, context.DeadlineExceeded) || end.Confirmed || end.ErrorCode != "auth" || end.Fallback != fallback || strings.Contains(end.Message, "secret") || strings.Contains(end.Message, "private.example") {
			t.Fatalf("unconfirmed/fallback result: %+v %v", end, err)
		}
		if h.call.Tasks()[0].Status != TaskRunning || len(h.inputs) != 1 {
			t.Fatal("provider failure canceled delegated work")
		}
	}
	for _, code := range []string{"not_configured", "auth", "quota", "network", "unexpected private text"} {
		end := StartFailure(config.VoiceCallConfig{}, code)
		if end.Confirmed || end.Fallback != config.VoiceCallFallbackHandsFree || strings.Contains(end.Message, "private") || end.ErrorCode == "" {
			t.Fatalf("start failure: %+v", end)
		}
	}
}

func TestLifecycleUsageRejectsNonFiniteValuesAndDoesNotGoBackwards(t *testing.T) {
	h := lifecycleHarness(t, config.VoiceCallConfig{}, nil)
	for _, seconds := range []float64{math.Inf(1), math.NaN(), -1} {
		if err := h.call.UpdateUsage(realtime.Usage{Seconds: seconds}); err == nil {
			t.Fatal("invalid usage accepted")
		}
	}
	for _, seconds := range []float64{5, 2} {
		if err := h.call.UpdateUsage(realtime.Usage{Seconds: seconds}); err != nil {
			t.Fatal(err)
		}
	}
	end, err := h.call.End(context.Background(), "owner")
	if err != nil || end.UsageSeconds != 5 {
		t.Fatalf("usage went backwards: %+v %v", end, err)
	}
}

func TestProviderTokenSnapshotsRemainSeparateFromCumulativeVoiceBilling(t *testing.T) {
	h := lifecycleHarness(t, config.VoiceCallConfig{}, nil)
	for _, tokens := range []realtime.TokenUsage{{PromptTokens: 100, TotalTokens: 120}, {PromptTokens: 80, ResponseTokens: 5, TotalTokens: 85}} {
		if err := h.call.UpdateTokenUsage(tokens); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.call.UpdateTokenUsage(realtime.TokenUsage{TotalTokens: -1}); err == nil {
		t.Fatal("negative token snapshot accepted")
	}
	end, err := h.call.End(context.Background(), "owner")
	if err != nil || end.UsageSeconds != 0 || end.Tokens.TotalTokens != 85 {
		t.Fatalf("provider tokens fabricated seconds or were summed: %+v %v", end, err)
	}
}
