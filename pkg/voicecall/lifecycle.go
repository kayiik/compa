package voicecall

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/kayiik/compa/pkg/config"
	"github.com/kayiik/compa/pkg/realtime"
)

const closeTimeout = 15 * time.Second

var ErrCallEnded = errors.New("voice call: call has ended")

// Ended is safe transport/chat metadata. Provider error text, close reasons,
// endpoints and credentials never reach this result. Closing a call does not
// cancel or relabel its reasoner's running tasks.
type Ended struct {
	Reason          string              `json:"reason"`
	DurationSeconds float64             `json:"duration_s"`
	UsageSeconds    float64             `json:"usage_s"`
	Confirmed       bool                `json:"confirmed"`
	Fallback        string              `json:"fallback"`
	ErrorCode       string              `json:"error_code,omitempty"`
	Message         string              `json:"message"`
	Tokens          realtime.TokenUsage `json:"tokens,omitzero"`
	RecordFailed    bool                `json:"record_failed,omitempty"`
}

func (c *Call) touchActivity() {
	c.activityMu.Lock()
	defer c.activityMu.Unlock()
	c.touchActivityLocked()
}

func (c *Call) touchActivityLocked() {
	if now := c.options.Now(); now.After(c.activityAt) {
		c.activityAt = now
	}
}

// Tick uses the injected clock; the service calls it from its bounded ticker.
// A task waiting for approval/answer is still active and prevents idle expiry.
func (c *Call) Tick(ctx context.Context) (*Ended, error) {
	c.mu.Lock()
	if c.ending.Load() {
		c.mu.Unlock()
		return nil, nil
	}
	now := c.options.Now()
	c.activityMu.Lock()
	lastActivity := c.activityAt
	reason := ""
	if now.Sub(c.startedAt) >= time.Duration(c.callConfig.EffectiveMaxMinutes())*time.Minute {
		reason = "max_length"
	} else if task := c.tasks[c.active]; (task == nil || task.terminal()) && now.Sub(lastActivity) >= time.Duration(c.callConfig.EffectiveIdleSeconds())*time.Second {
		reason = "idle"
	}
	if reason == "" {
		c.activityMu.Unlock()
		c.mu.Unlock()
		return nil, c.FlushProgress(ctx)
	}
	// Reserve expiry while speech/activity and task state are still locked;
	// new activity cannot race the decision and be discarded by a later End.
	c.ending.Store(true)
	duration := max(0, now.Sub(c.startedAt).Seconds())
	c.activityMu.Unlock()
	c.mu.Unlock()
	end, err := c.finishEnd(ctx, reason, duration)
	return &end, err
}

func (c *Call) UpdateUsage(usage realtime.Usage) error {
	if math.IsNaN(usage.Seconds) || math.IsInf(usage.Seconds, 0) || usage.Seconds < 0 {
		return errors.New("voice call: invalid cumulative usage")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ended != nil {
		return ErrCallEnded
	}
	c.usage = max(c.usage, usage.Seconds)
	return nil
}

func (c *Call) UpdateTokenUsage(usage realtime.TokenUsage) error {
	if usage.PromptTokens < 0 || usage.ResponseTokens < 0 || usage.TotalTokens < 0 || usage.CachedTokens < 0 || usage.ThoughtTokens < 0 {
		return errors.New("voice call: invalid token usage")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ended != nil {
		return ErrCallEnded
	}
	c.tokens = usage
	return nil
}

// End is idempotent. Close runs outside the task mutex so provider usage/events
// can settle during the grace period. Adapters must honor its <=15s deadline.
// The caller uses a fresh cleanup context when its connection was cancelled.
func (c *Call) End(ctx context.Context, reason string) (Ended, error) {
	if !validEndReason(reason) {
		return Ended{}, errors.New("voice call: invalid end reason")
	}
	c.mu.Lock()
	if c.ended != nil {
		defer c.mu.Unlock()
		return *c.ended, c.closeError
	}
	if c.ending.Load() {
		done := c.closeDone
		c.mu.Unlock()
		select {
		case <-done:
			c.mu.Lock()
			defer c.mu.Unlock()
			return *c.ended, c.closeError
		case <-ctx.Done():
			return Ended{}, ctx.Err()
		}
	}
	c.ending.Store(true)
	duration := max(0, c.options.Now().Sub(c.startedAt).Seconds())
	c.mu.Unlock()
	return c.finishEnd(ctx, reason, duration)
}

func (c *Call) finishEnd(ctx context.Context, reason string, duration float64) (Ended, error) {
	closeCtx, cancel := context.WithTimeout(ctx, closeTimeout)
	closed, err := c.options.Talker.Close(closeCtx)
	// An adapter returning nil after its deadline is not confirmed closure.
	if err == nil {
		err = closeCtx.Err()
	}
	cancel()
	c.mu.Lock()
	defer c.mu.Unlock()
	if !math.IsNaN(closed.Usage.Seconds) && !math.IsInf(closed.Usage.Seconds, 0) && closed.Usage.Seconds >= 0 {
		c.usage = max(c.usage, closed.Usage.Seconds)
	}
	end := endResult(c.callConfig, reason)
	end.DurationSeconds, end.UsageSeconds, end.Confirmed = duration, c.usage, err == nil
	end.Tokens = c.tokens
	c.ended, c.closeError = &end, err
	close(c.closeDone)
	return end, err
}

// Fail handles a normalized fatal provider error. Raw provider messages are
// intentionally ignored. The service also uses StartFailure if Start failed
// before a Call could be built.
func (c *Call) Fail(ctx context.Context, failure realtime.Error) (Ended, error) {
	return c.End(ctx, failureCode(failure.Code))
}

func StartFailure(settings config.VoiceCallConfig, code string) Ended {
	return endResult(settings, failureCode(code))
}

func failureCode(code string) string {
	switch code {
	case "not_configured", "auth", "quota", "network":
		return code
	default:
		return "provider"
	}
}

func validEndReason(reason string) bool {
	switch reason {
	case "owner", "idle", "max_length", "disconnected", "not_configured", "auth", "quota", "network", "provider":
		return true
	}
	return false
}

func endResult(settings config.VoiceCallConfig, reason string) Ended {
	end := Ended{Reason: reason, Fallback: config.VoiceCallFallbackNone}
	switch reason {
	case "owner":
		end.Message = "The voice call ended. Any running task continues in the chat."
	case "idle":
		end.Message = "The voice call ended after being idle."
	case "max_length":
		end.Message = "The voice call reached its maximum length. Any running task continues in the chat."
	case "disconnected":
		end.Message = "The voice call disconnected. Any running task continues in the chat."
	default:
		end.ErrorCode, end.Fallback = reason, settings.EffectiveFallback()
		message := map[string]string{
			"not_configured": "No voice-call target is configured.",
			"auth":           "The voice-call provider could not authenticate.",
			"quota":          "The voice-call provider reached its quota or rate limit.",
			"network":        "The voice call lost its provider connection.",
			"provider":       "The voice-call provider failed.",
		}[reason]
		end.Message = message + " Any running task continues in the chat."
	}
	return end
}
