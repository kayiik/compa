package voicecall

import (
	"errors"
	"time"
)

const (
	pcmBytesPerSecond = 24000 * 2
	pcmFrameBytes     = pcmBytesPerSecond / 50 // 20ms
	maxPacedAudio     = 30 * pcmBytesPerSecond
)

// PacingQueue bounds provider bursts to 30s and releases at most one 20ms
// frame per call to Next, with <=100ms lead. It never catches up an old wall
// clock schedule in a burst after a stalled socket. The socket owns the queue.
type PacingQueue struct {
	audio []byte
	next  time.Time
}

func (p *PacingQueue) Push(audio []byte) error {
	if len(audio)%2 != 0 {
		return errors.New("voice call: invalid output PCM")
	}
	if len(p.audio)+len(audio) > maxPacedAudio {
		return errors.New("voice call: output audio queue is full")
	}
	p.audio = append(p.audio, audio...)
	return nil
}

func (p *PacingQueue) Next(now time.Time) []byte {
	if len(p.audio) == 0 || !p.next.IsZero() && p.next.After(now.Add(100*time.Millisecond)) {
		return nil
	}
	size := min(pcmFrameBytes, len(p.audio))
	frame := append([]byte(nil), p.audio[:size]...)
	p.audio = p.audio[size:]
	if p.next.Before(now) {
		p.next = now
	}
	p.next = p.next.Add(time.Duration(size) * time.Second / pcmBytesPerSecond)
	return frame
}

func (p *PacingQueue) Flush()                           { p.audio = nil; p.next = time.Time{} }
func (p *PacingQueue) Empty() bool                      { return len(p.audio) == 0 }
func (p *PacingQueue) Lead(now time.Time) time.Duration { return max(0, p.next.Sub(now)) }
