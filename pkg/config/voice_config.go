package config

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	VoiceModePushToTalk = "push_to_talk"
	VoiceModeHandsFree  = "hands_free"
)

// NormalizeVoiceMode maps older config names to the current voice modes.
func NormalizeVoiceMode(mode string) string {
	switch mode = strings.TrimSpace(mode); mode {
	case "", "cascade", VoiceModePushToTalk:
		return VoiceModePushToTalk
	case "live", VoiceModeHandsFree:
		return VoiceModeHandsFree
	default:
		return mode
	}
}

var voiceLanguageCode = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)

func (v VoiceConfig) Validate() error {
	mode := NormalizeVoiceMode(v.Mode)
	if mode != VoiceModePushToTalk && mode != VoiceModeHandsFree {
		return fmt.Errorf("voice.mode must be push_to_talk or hands_free")
	}
	if language := strings.TrimSpace(v.STTLanguage); language != "" && (len(language) > 32 || !voiceLanguageCode.MatchString(language)) {
		return fmt.Errorf("voice.stt_language must be a language code such as en, pt or zh")
	}
	return v.Call.Validate()
}
