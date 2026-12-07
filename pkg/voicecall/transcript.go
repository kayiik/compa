package voicecall

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kayiik/compa/pkg/realtime"
	"github.com/kayiik/compa/pkg/tokenizer"
)

var (
	ErrNoFreshSpeech  = errors.New("voice call: no fresh request was transcribed; ask the owner to repeat")
	ErrTranscriptFull = errors.New("voice call: transcript buffer limit reached")
)

const (
	maxTranscriptBytes         = 1 << 20
	maxTranscriptFragments     = 65_536
	maxTranscriptFragmentBytes = 8 << 10
	lateTranscriptWait         = 500 * time.Millisecond
)

type ReconstructedRequest struct {
	Text    string
	Context string
	// LastGroup is diagnostic context, never a substitute request to execute.
	LastGroup string
}

type TranscriptBuffer struct {
	mu        sync.Mutex
	fragments []realtime.Transcript
	seen      map[realtime.Transcript]struct{}
	bytes     int
	changed   chan struct{}
}

func NewTranscriptBuffer() *TranscriptBuffer { return &TranscriptBuffer{changed: make(chan struct{})} }

func (b *TranscriptBuffer) Add(fragment realtime.Transcript) error {
	if fragment.Speaker != realtime.SpeakerUser && fragment.Speaker != realtime.SpeakerAssistant || fragment.StartMs < 0 || fragment.EndMs < fragment.StartMs {
		return fmt.Errorf("voice call: invalid transcript fragment")
	}
	if strings.TrimSpace(fragment.Text) == "" {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, exists := b.seen[fragment]; exists {
		return nil
	}
	if len(fragment.Text) > maxTranscriptFragmentBytes || b.bytes+len(fragment.Text) > maxTranscriptBytes || len(b.fragments) >= maxTranscriptFragments {
		return ErrTranscriptFull
	}
	b.fragments = append(b.fragments, fragment)
	if b.seen == nil {
		b.seen = make(map[realtime.Transcript]struct{})
	}
	b.seen[fragment] = struct{}{}
	b.bytes += len(fragment.Text)
	if b.changed != nil {
		close(b.changed)
	}
	b.changed = make(chan struct{})
	return nil
}

func (b *TranscriptBuffer) snapshot() ([]realtime.Transcript, <-chan struct{}) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.changed == nil {
		b.changed = make(chan struct{})
	}
	fragments := append([]realtime.Transcript(nil), b.fragments...)
	sort.SliceStable(fragments, func(i, j int) bool {
		if fragments[i].StartMs != fragments[j].StartMs {
			return fragments[i].StartMs < fragments[j].StartMs
		}
		return fragments[i].EndMs < fragments[j].EndMs
	})
	return fragments, b.changed
}

func (b *TranscriptBuffer) Fragments() []realtime.Transcript {
	fragments, _ := b.snapshot()
	return fragments
}

// Request waits at most 500 ms for late native-delegation transcript deltas.
// A successor owner fragment proves the offset window is complete sooner.
func (b *TranscriptBuffer) Request(ctx context.Context, since, until int64) (ReconstructedRequest, error) {
	if since < 0 || until < since {
		return ReconstructedRequest{}, fmt.Errorf("voice call: invalid delegation window")
	}
	timer := time.NewTimer(lateTranscriptWait)
	defer timer.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return ReconstructedRequest{}, err
		}
		fragments, changed := b.snapshot()
		ready := false
		for _, fragment := range fragments {
			if fragment.Speaker == realtime.SpeakerUser && fragment.StartMs >= until {
				ready = true
				break
			}
		}
		if ready {
			return reconstruct(fragments, since, until)
		}
		select {
		case <-changed:
		case <-timer.C:
			current, _ := b.snapshot()
			return reconstruct(current, since, until)
		case <-ctx.Done():
			return ReconstructedRequest{}, ctx.Err()
		}
	}
}

func reconstruct(fragments []realtime.Transcript, since, until int64) (ReconstructedRequest, error) {
	var selected []realtime.Transcript
	before := until
	for _, fragment := range fragments {
		if fragment.Speaker == realtime.SpeakerUser && fragment.StartMs < until &&
			(fragment.EndMs > since || fragment.StartMs == fragment.EndMs && fragment.StartMs >= since) {
			selected = append(selected, fragment)
			if fragment.StartMs < before {
				before = fragment.StartMs
			}
		}
	}
	result := ReconstructedRequest{Text: joinTranscript(selected), Context: transcriptContext(fragments, before)}
	if result.Text != "" {
		return result, nil
	}
	var last []realtime.Transcript
	for _, fragment := range fragments {
		if fragment.StartMs >= until {
			break
		}
		if fragment.Speaker == realtime.SpeakerAssistant {
			last = nil
		} else {
			last = append(last, fragment)
		}
	}
	// If the last speaker was the assistant, find the owner's previous group.
	if len(last) == 0 {
		for i := len(fragments) - 1; i >= 0; i-- {
			fragment := fragments[i]
			if fragment.StartMs >= until {
				continue
			}
			if fragment.Speaker == realtime.SpeakerUser {
				last = append([]realtime.Transcript{fragment}, last...)
			} else if len(last) > 0 {
				break
			}
		}
	}
	result.LastGroup = joinTranscript(last)
	return result, ErrNoFreshSpeech
}

func joinTranscript(fragments []realtime.Transcript) string {
	var out string
	var previous realtime.Transcript
	for i, fragment := range fragments {
		text := fragment.Text
		if i == 0 {
			out, previous = text, fragment
			continue
		}
		if fragment.StartMs < previous.EndMs {
			left, right := []rune(out), []rune(text)
			common := min(len(left), len(right))
			for ; common > 0; common-- {
				if string(left[len(left)-common:]) == string(right[:common]) {
					break
				}
			}
			out += string(right[common:])
		} else if fragment.StartMs-previous.EndMs >= 250 {
			out += " " + text
		} else {
			out += text
		}
		previous = fragment
	}
	return strings.Join(strings.Fields(out), " ")
}

func transcriptContext(fragments []realtime.Transcript, before int64) string {
	var groups [][]realtime.Transcript
	for _, fragment := range fragments {
		if fragment.EndMs > before || fragment.StartMs >= before {
			continue
		}
		if len(groups) == 0 || groups[len(groups)-1][0].Speaker != fragment.Speaker {
			groups = append(groups, nil)
		}
		groups[len(groups)-1] = append(groups[len(groups)-1], fragment)
	}
	var lines []string
	bytes := 0
	for i := len(groups) - 1; i >= 0; i-- {
		fragment := groups[i][0]
		label := "Owner: "
		if fragment.Speaker == realtime.SpeakerAssistant {
			label = "Compa (voice): "
		}
		line := label + joinTranscript(groups[i])
		remaining := 2000 - bytes
		if remaining <= len(label) {
			break
		}
		if len(line)+1 > remaining {
			line = utf8Prefix(line, remaining-1)
		}
		if tokenizer.EstimateTextTokens(line) > remaining {
			break
		}
		lines = append(lines, line)
		bytes += len(line) + 1
	}
	for i, j := 0, len(lines)-1; i < j; i, j = i+1, j-1 {
		lines[i], lines[j] = lines[j], lines[i]
	}
	return strings.Join(lines, "\n")
}
