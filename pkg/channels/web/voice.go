package web

import (
	"context"
	"encoding/base64"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/channels"
	"github.com/kayiik/compa/pkg/media"
)

func (c *WebChannel) VoiceTranscribed(_ context.Context, chatID string, result bus.VoiceTranscript) error {
	archive, err := c.voiceStore()
	if err != nil {
		return err
	}
	recording, err := archive.Load(result.RecordingID)
	if err != nil {
		return err
	}
	if recording.MessageID != result.MessageID {
		return fmt.Errorf("voice transcript message id mismatch")
	}
	if err := archive.SetTranscript(result.RecordingID, result.Text, result.Error); err != nil {
		return err
	}
	payload := map[string]any{"message_id": result.MessageID, "url": recording.URL(), "duration_ms": recording.DurationMS}
	if result.Error != "" {
		payload[PayloadKeyError] = result.Error
	} else {
		payload["text"] = result.Text
	}
	return c.broadcast(chatID, newMessage(TypeMessageTranscript, payload))
}

func (c *WebChannel) voiceStore() (media.VoiceStore, error) {
	source := c.sessionHistory.Load()
	if source == nil {
		return media.VoiceStore{}, fmt.Errorf("voice storage unavailable")
	}
	reader := (*source)()
	if reader.Dir == "" {
		return media.VoiceStore{}, fmt.Errorf("voice storage unavailable")
	}
	return media.VoiceStore{Dir: filepath.Join(reader.Dir, "voice")}, nil
}

func (c *WebChannel) receiveVoice(sessionID, messageID string, raw any) (media.VoiceRecording, string, error) {
	value, ok := raw.(string)
	if !ok {
		return media.VoiceRecording{}, "", fmt.Errorf("voice must be a PCM WAV data URL")
	}
	encoded, ok := strings.CutPrefix(value, "data:audio/wav;base64,")
	if !ok || len(encoded) > base64.StdEncoding.EncodedLen(media.MaxVoiceBytes) {
		return media.VoiceRecording{}, "", fmt.Errorf("voice must be a PCM WAV data URL of at most 8 MiB")
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return media.VoiceRecording{}, "", fmt.Errorf("invalid base64 voice recording")
	}
	archive, err := c.voiceStore()
	if err != nil {
		return media.VoiceRecording{}, "", err
	}
	store := c.GetMediaStore()
	if store == nil {
		return media.VoiceRecording{}, "", fmt.Errorf("media store unavailable")
	}
	recording, err := archive.Create(sessionID, messageID, data)
	if err != nil {
		return media.VoiceRecording{}, "", err
	}
	path, meta, err := archive.Resolve(recording.ID)
	if err != nil {
		_ = archive.Delete(recording.ID)
		return media.VoiceRecording{}, "", err
	}
	ref, err := store.Store(path, meta, channels.BuildMediaScope(c.Name(), "web:"+sessionID, messageID))
	if err != nil {
		_ = archive.Delete(recording.ID)
	}
	return recording, ref, err
}
