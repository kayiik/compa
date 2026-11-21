package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVoiceConfigSTTViaChatIsAnExplicitOptIn(t *testing.T) {
	if DefaultConfig().Voice.STTViaChat {
		t.Fatal("stt_via_chat defaults on")
	}
	raw, err := json.Marshal(VoiceConfig{STTTarget: "a/b"})
	if err != nil || strings.Contains(string(raw), "stt_via_chat") {
		t.Fatalf("off stt_via_chat marshals as %s (%v)", raw, err)
	}
	var voice VoiceConfig
	if err := json.Unmarshal([]byte(`{"stt_target":"a/chat","stt_via_chat":true}`), &voice); err != nil || !voice.STTViaChat {
		t.Fatalf("stt_via_chat = %#v (%v)", voice, err)
	}
}

func TestVoiceReplyPreferencesLoadOlderConfigsAndKeepExplicitOptOut(t *testing.T) {
	t.Setenv(EnvHome, t.TempDir())
	path := filepath.Join(t.TempDir(), "config.json")
	for _, tc := range []struct {
		voice string
		speak bool
		notes bool
	}{
		{`{"enabled":true,"tts_target":"voice/tts"}`, true, false},
		{`{"speak_replies":false,"reply_to_voice_notes":true}`, false, true},
	} {
		if err := os.WriteFile(path, []byte(`{"voice":`+tc.voice+`}`), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadConfig(path)
		if err != nil || cfg.Voice.SpeakReplies != tc.speak || cfg.Voice.ReplyToVoiceNotes != tc.notes {
			t.Fatalf("load %s: %+v, %v", tc.voice, cfg, err)
		}
		if err := SaveConfig(path, cfg); err != nil {
			t.Fatal(err)
		}
		loaded, err := LoadConfig(path)
		if err != nil || loaded.Voice.SpeakReplies != tc.speak || loaded.Voice.ReplyToVoiceNotes != tc.notes {
			t.Fatalf("preference lost on round trip: %+v, %v", loaded, err)
		}
	}
}

func TestVoiceModesLoadAliasesAndSaveCanonicalNames(t *testing.T) {
	t.Setenv(EnvHome, t.TempDir())
	path := filepath.Join(t.TempDir(), "config.json")
	for old, canonical := range map[string]string{"cascade": VoiceModePushToTalk, "live": VoiceModeHandsFree,
		"push_to_talk": VoiceModePushToTalk, "hands_free": VoiceModeHandsFree, "": VoiceModePushToTalk} {
		if err := os.WriteFile(path, []byte(`{"voice":{"mode":"`+old+`"}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadConfig(path)
		if err != nil || cfg.Voice.Mode != canonical {
			t.Fatalf("%q => %+v, %v", old, cfg, err)
		}
		if err := SaveConfig(path, cfg); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(raw), `"mode": "`+canonical+`"`) {
			t.Fatalf("saved mode %q: %s, %v", canonical, raw, err)
		}
	}
}

func TestVoiceLanguageValidation(t *testing.T) {
	for language, valid := range map[string]bool{"": true, "en": true, "pt-BR": true, "zh-Hant": true, "\ninvalid": false, "English": false, "en us": false} {
		err := (VoiceConfig{STTLanguage: language}).Validate()
		if (err == nil) != valid {
			t.Fatalf("language %q: %v, valid=%v", language, err, valid)
		}
	}
}
