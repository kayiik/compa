package voicecall

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/kayiik/compa/pkg/realtime"
	"github.com/kayiik/compa/pkg/tokenizer"
)

func addFragment(t *testing.T, b *TranscriptBuffer, speaker realtime.Speaker, start, end int64, text string) {
	t.Helper()
	if err := b.Add(realtime.Transcript{Speaker: speaker, StartMs: start, EndMs: end, Text: text}); err != nil {
		t.Fatal(err)
	}
}

func TestRequestWaitsForLateTranscriptAndExcludesTheNextWindow(t *testing.T) {
	b := NewTranscriptBuffer()
	addFragment(t, b, realtime.SpeakerAssistant, 0, 100, "Which color?")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	type outcome struct {
		request ReconstructedRequest
		err     error
	}
	done := make(chan outcome, 1)
	go func() { request, err := b.Request(ctx, 100, 500); done <- outcome{request, err} }()
	time.Sleep(10 * time.Millisecond) // deliberately model a late transcription fragment
	addFragment(t, b, realtime.SpeakerUser, 100, 400, "Blue")
	addFragment(t, b, realtime.SpeakerUser, 500, 600, " next request")
	select {
	case result := <-done:
		if result.err != nil || result.request.Text != "Blue" || result.request.Context != "Compa (voice): Which color?" {
			t.Fatalf("rebuilt request = %+v, %v", result.request, result.err)
		}
	case <-ctx.Done():
		t.Fatal("late transcript did not unblock request reconstruction")
	}
}

func TestEmptyDelegationNeverReplaysAnOldAction(t *testing.T) {
	b := NewTranscriptBuffer()
	addFragment(t, b, realtime.SpeakerUser, 0, 100, "delete the file")
	addFragment(t, b, realtime.SpeakerAssistant, 100, 200, "Done.")
	addFragment(t, b, realtime.SpeakerUser, 300, 400, "future request")
	request, err := b.Request(context.Background(), 200, 300)
	if !errors.Is(err, ErrNoFreshSpeech) || request.Text != "" || request.LastGroup != "delete the file" {
		t.Fatalf("old action could be replayed: %+v, %v", request, err)
	}
}

func TestTranscriptOverlapsAreDeduplicatedAndDeltaSpacingIsPreserved(t *testing.T) {
	var b TranscriptBuffer // the zero value is usable too
	addFragment(t, &b, realtime.SpeakerUser, 200, 400, "world")
	addFragment(t, &b, realtime.SpeakerUser, 100, 300, "hello wor")
	addFragment(t, &b, realtime.SpeakerUser, 100, 300, "hello wor")
	addFragment(t, &b, realtime.SpeakerUser, 500, 700, " again")
	addFragment(t, &b, realtime.SpeakerUser, 800, 900, "future")
	request, err := b.Request(context.Background(), 100, 800)
	if err != nil || request.Text != "hello world again" || len(b.Fragments()) != 4 {
		t.Fatalf("overlap = %+v, %v", request, err)
	}
}

func TestTranscriptContextKeepsRecentSpeechWithinItsBudget(t *testing.T) {
	b := NewTranscriptBuffer()
	for i := 0; i < 10; i++ {
		speaker := realtime.SpeakerUser
		if i%2 == 1 {
			speaker = realtime.SpeakerAssistant
		}
		addFragment(t, b, speaker, int64(i*100), int64(i*100+50), fmt.Sprintf("recent-%d ", i)+strings.Repeat("你好", 150))
	}
	addFragment(t, b, realtime.SpeakerUser, 2000, 2050, "request")
	addFragment(t, b, realtime.SpeakerUser, 2100, 2150, "future")
	request, err := b.Request(context.Background(), 2000, 2100)
	if err != nil || len(request.Context) > 2000 || tokenizer.EstimateTextTokens(request.Context) > 2000 || !utf8.ValidString(request.Context) || !strings.Contains(request.Context, "recent-9") || strings.Contains(request.Context, "recent-0") {
		t.Fatalf("context budget = bytes %d, estimated %d, err %v", len(request.Context), tokenizer.EstimateTextTokens(request.Context), err)
	}
}

func TestTranscriptWaitCancellationAndStorageBounds(t *testing.T) {
	b := NewTranscriptBuffer()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := b.Request(ctx, 0, 100); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled reconstruction: %v", err)
	}
	if err := b.Add(realtime.Transcript{Speaker: realtime.SpeakerUser, Text: strings.Repeat("x", maxTranscriptFragmentBytes+1)}); !errors.Is(err, ErrTranscriptFull) {
		t.Fatalf("oversized fragment: %v", err)
	}
	if err := b.Add(realtime.Transcript{Speaker: realtime.SpeakerUser, StartMs: 100, EndMs: 0, Text: "invalid"}); err == nil {
		t.Fatal("invalid offsets accepted")
	}
}
