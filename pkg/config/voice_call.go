package config

import (
	"fmt"
	"math"
	"strings"
	"time"
)

const (
	VoiceCallProtocolGPTLive    = "gpt-live"
	VoiceCallProtocolGeminiLive = "gemini-live"
	VoiceCallFallbackNone       = "none"
	VoiceCallFallbackHandsFree  = "hands_free"
)

// VoiceCallConfig selects a realtime protocol on an existing provider instance.
// It owns no endpoint or credential. Zero limits/fallback use the defaults,
// including when older callers construct a zero-valued VoiceConfig in Go.
type VoiceCallConfig struct {
	Target      string `json:"target,omitempty"`
	Voice       string `json:"voice,omitempty"`
	Language    string `json:"language,omitempty"`
	MaxMinutes  int    `json:"max_minutes"`
	IdleSeconds int    `json:"idle_seconds"`
	Fallback    string `json:"fallback"`
	Protocol    string `json:"protocol,omitempty"`
}

func DefaultVoiceCallConfig() VoiceCallConfig {
	return VoiceCallConfig{MaxMinutes: 30, IdleSeconds: 120, Fallback: VoiceCallFallbackHandsFree}
}

func (v VoiceCallConfig) EffectiveMaxMinutes() int {
	if v.MaxMinutes == 0 {
		return 30
	}
	return v.MaxMinutes
}

func (v VoiceCallConfig) EffectiveIdleSeconds() int {
	if v.IdleSeconds == 0 {
		return 120
	}
	return v.IdleSeconds
}

func (v VoiceCallConfig) EffectiveFallback() string {
	if fallback := strings.TrimSpace(v.Fallback); fallback != "" {
		return fallback
	}
	return VoiceCallFallbackHandsFree
}

func (v VoiceCallConfig) Validate() error {
	if target := strings.TrimSpace(v.Target); target != "" {
		if _, err := ParseExactModelTarget(target); err != nil {
			return fmt.Errorf("voice.call.target: %w", err)
		}
	}
	if language := strings.TrimSpace(v.Language); language != "" && (len(language) > 32 || !voiceLanguageCode.MatchString(language)) {
		return fmt.Errorf("voice.call.language must be a language code such as en or pt-BR")
	}
	if v.MaxMinutes < 0 || int64(v.MaxMinutes) > math.MaxInt64/int64(time.Minute) {
		return fmt.Errorf("voice.call.max_minutes must be nonnegative and fit a duration; zero uses 30 minutes")
	}
	if v.IdleSeconds < 0 || int64(v.IdleSeconds) > math.MaxInt64/int64(time.Second) {
		return fmt.Errorf("voice.call.idle_seconds must be nonnegative and fit a duration; zero uses 120 seconds")
	}
	switch v.EffectiveFallback() {
	case VoiceCallFallbackNone, VoiceCallFallbackHandsFree:
	default:
		return fmt.Errorf("voice.call.fallback must be none or hands_free")
	}
	switch strings.TrimSpace(v.Protocol) {
	case "", VoiceCallProtocolGPTLive, VoiceCallProtocolGeminiLive:
	default:
		return fmt.Errorf("voice.call.protocol must be gpt-live or gemini-live")
	}
	return nil
}

// ResolveProtocol chooses a configured wire protocol, not a chat capability or
// proof of live-provider support. Explicit protocol overrides allow custom
// endpoints/model aliases. Otherwise only the documented kind/model pairs are
// inferred. Runtime resolution must also check instance state and credentials.
func (v VoiceCallConfig) ResolveProtocol(instance *ProviderInstanceConfig) (string, error) {
	if err := v.Validate(); err != nil {
		return "", err
	}
	target, err := ParseExactModelTarget(v.Target)
	if err != nil {
		return "", fmt.Errorf("voice.call.target: %w", err)
	}
	if instance == nil || instance.ID != target.InstanceID {
		return "", fmt.Errorf("voice.call.target provider instance is unavailable")
	}
	if protocol := strings.TrimSpace(v.Protocol); protocol != "" {
		return protocol, nil
	}
	model := strings.ToLower(target.ModelID)
	switch strings.ToLower(strings.TrimSpace(instance.ProviderKind)) {
	case "openai":
		if strings.HasPrefix(model, "gpt-live") {
			return VoiceCallProtocolGPTLive, nil
		}
	case "google", "gemini":
		model = strings.TrimPrefix(model, "models/")
		if strings.HasPrefix(model, "gemini-") && (strings.Contains(model, "-native-audio") || strings.Contains(model, "-live")) {
			return VoiceCallProtocolGeminiLive, nil
		}
	}
	return "", fmt.Errorf("voice.call.target needs openai/gpt-live* or a google/gemini live/native-audio model; for a custom endpoint set voice.call.protocol to gpt-live or gemini-live")
}

// ValidateVoiceCallTarget checks pairs that can be checked locally. Like other
// model selections, a missing instance must not make the whole config
// unloadable; the call service rejects it when starting/testing a call.
func (c *Config) ValidateVoiceCallTarget() error {
	if c == nil || strings.TrimSpace(c.Voice.Call.Target) == "" {
		return nil
	}
	target, err := ParseExactModelTarget(c.Voice.Call.Target)
	if err != nil {
		return fmt.Errorf("voice.call.target: %w", err)
	}
	for _, instance := range c.ProviderInstances {
		if instance != nil && instance.ID == target.InstanceID {
			_, err := c.Voice.Call.ResolveProtocol(instance)
			return err
		}
	}
	return nil
}
