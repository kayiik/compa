package config

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestVoiceCallDefaultsLoadOlderConfigsWithoutEnablingCalls(t *testing.T) {
	t.Setenv(EnvHome, t.TempDir())
	path := filepath.Join(t.TempDir(), "config.json")
	for _, raw := range []string{`{}`, `{"voice":{"enabled":true,"stt_target":"gone/whisper-1"}}`, `{"voice":{"call":{}}}`} {
		if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadConfig(path)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Voice.Call != DefaultVoiceCallConfig() || cfg.Voice.Call.Target != "" {
			t.Fatalf("old config %s lost safe call defaults: %+v", raw, cfg.Voice.Call)
		}
	}
	zero := VoiceCallConfig{}
	if zero.EffectiveMaxMinutes() != 30 || zero.EffectiveIdleSeconds() != 120 || zero.EffectiveFallback() != VoiceCallFallbackHandsFree || zero.Validate() != nil {
		t.Fatal("zero-valued call config does not use bounded defaults")
	}
}

func TestVoiceCallConfigRejectsInvalidSettings(t *testing.T) {
	tests := []struct {
		value VoiceCallConfig
		field string
	}{
		{VoiceCallConfig{Target: "chat-route"}, "target"},
		{VoiceCallConfig{Target: "OpenAI/gpt-live-1"}, "target"},
		{VoiceCallConfig{Target: "openai/a model"}, "target"},
		{VoiceCallConfig{Protocol: "responses"}, "protocol"},
		{VoiceCallConfig{Fallback: "retry_forever"}, "fallback"},
		{VoiceCallConfig{Language: "English"}, "language"},
		{VoiceCallConfig{Language: "en\nUS"}, "language"},
		{VoiceCallConfig{MaxMinutes: -1}, "max_minutes"},
		{VoiceCallConfig{IdleSeconds: -1}, "idle_seconds"},
		{VoiceCallConfig{MaxMinutes: int(math.MaxInt64/int64(time.Minute)) + 1}, "max_minutes"},
	}
	if strconv.IntSize == 64 {
		overflow := int64(math.MaxInt64)/int64(time.Second) + 1
		tests = append(tests, struct {
			value VoiceCallConfig
			field string
		}{VoiceCallConfig{IdleSeconds: int(overflow)}, "idle_seconds"})
	}
	for _, tc := range tests {
		cfg := DefaultConfig()
		cfg.Voice.Call = tc.value
		if err := cfg.ValidateSettings(); err == nil || !strings.Contains(err.Error(), "voice.call."+tc.field) {
			t.Fatalf("invalid %+v: %v", tc.value, err)
		}
	}
	if err := (VoiceCallConfig{Target: "a/custom/model", Protocol: VoiceCallProtocolGPTLive, Language: "zh-Hant", Fallback: VoiceCallFallbackNone}).Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestVoiceCallProtocolUsesOnlyExplicitOrSupportedKindModelPairs(t *testing.T) {
	for _, tc := range []struct {
		kind, model, override, want string
	}{
		{"openai", "gpt-live-1", "", VoiceCallProtocolGPTLive},
		{"openai", "gpt-live-1-preview", "", VoiceCallProtocolGPTLive},
		{"google", "gemini-2.5-flash-native-audio-preview", "", VoiceCallProtocolGeminiLive},
		{"gemini", "gemini-2.0-flash-live-001", "", VoiceCallProtocolGeminiLive},
		{"google", "models/gemini-2.5-flash-native-audio-latest", "", VoiceCallProtocolGeminiLive},
		{"custom", "owner-model-alias", VoiceCallProtocolGPTLive, VoiceCallProtocolGPTLive},
		{"custom", "owner-model-alias", VoiceCallProtocolGeminiLive, VoiceCallProtocolGeminiLive},
		{"openai", "gpt-4o-realtime-preview", "", ""},
		{"anthropic", "gpt-live-1", "", ""},
		{"google", "gemini-2.5-flash", "", ""},
		{"google", "deliver-chat", "", ""},
		{"custom", "gpt-live-1", "", ""},
	} {
		value := VoiceCallConfig{Target: "voice/" + tc.model, Protocol: tc.override}
		instance := &ProviderInstanceConfig{ID: "voice", ProviderKind: tc.kind}
		got, err := value.ResolveProtocol(instance)
		if got != tc.want || (err == nil) != (tc.want != "") {
			t.Fatalf("%s/%s override=%s: %q, %v", tc.kind, tc.model, tc.override, got, err)
		}
		if err != nil && !strings.Contains(err.Error(), "voice.call.protocol") {
			t.Fatalf("unsupported pair did not name the available protocols: %v", err)
		}
	}
	value := VoiceCallConfig{Target: "gone/gpt-live-1", Protocol: VoiceCallProtocolGPTLive}
	for _, instance := range []*ProviderInstanceConfig{nil, {ID: "different", ProviderKind: "openai"}} {
		if _, err := value.ResolveProtocol(instance); err == nil {
			t.Fatal("protocol override bypassed a missing/mismatched instance")
		}
	}
}

func TestVoiceCallConfigLoadChecksKnownPairsAndKeepsDanglingTargetsLoadable(t *testing.T) {
	t.Setenv(EnvHome, t.TempDir())
	for _, tc := range []struct {
		call VoiceCallConfig
		kind string
		want bool
	}{
		{VoiceCallConfig{Target: "voice/gpt-live-1"}, "openai", true},
		{VoiceCallConfig{Target: "voice/ordinary-chat"}, "openai", false},
		{VoiceCallConfig{Target: "voice/ordinary-chat", Protocol: VoiceCallProtocolGPTLive}, "custom", true},
		{VoiceCallConfig{Target: "gone/gpt-live-1"}, "openai", true},
	} {
		cfg := DefaultConfig()
		cfg.Voice.Call = tc.call
		instance := validProviderInstance("voice")
		instance.ProviderKind = tc.kind
		cfg.ProviderInstances = []*ProviderInstanceConfig{instance}
		raw, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "config.json")
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		_, err = LoadConfig(path)
		if (err == nil) != tc.want {
			t.Fatalf("load target=%s kind=%s: %v, want valid=%v", tc.call.Target, tc.kind, err, tc.want)
		}
	}
}

func TestVoiceCallSettingsSurviveSaveAndStrictExampleConfig(t *testing.T) {
	t.Setenv(EnvHome, t.TempDir())
	cfg := DefaultConfig()
	cfg.Voice.Call = VoiceCallConfig{Target: "voice/gpt-live-1", Voice: "sage", Language: "pt-BR", MaxMinutes: 5, IdleSeconds: 20, Fallback: VoiceCallFallbackNone, Protocol: VoiceCallProtocolGPTLive}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := SaveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadConfig(path)
	if err != nil || loaded.Voice.Call != cfg.Voice.Call {
		t.Fatalf("call settings lost on round trip: %v", err)
	}
	example, err := LoadConfig(filepath.Join("..", "..", "config", "config.example.json"))
	if err != nil || example.Voice.Call != DefaultVoiceCallConfig() {
		t.Fatalf("example call defaults do not load strictly: %v", err)
	}
}
