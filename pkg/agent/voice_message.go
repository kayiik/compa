package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/kayiik/compa/pkg/audio/voice"
	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/channels"
	"github.com/kayiik/compa/pkg/logger"
	"github.com/kayiik/compa/pkg/providers"
)

func recordedWebVoice(msg bus.InboundMessage) bool {
	return msg.Context.Raw[bus.MetadataKeyVoiceID] != ""
}

func failedRecordedVoice(msg bus.InboundMessage) bool {
	return recordedWebVoice(msg) && msg.Context.Raw[bus.MetadataKeyVoiceError] != ""
}

func recordedVoiceMetadata(inbound *bus.InboundContext) *providers.VoiceMessage {
	if inbound == nil || inbound.Raw[bus.MetadataKeyVoiceID] == "" && inbound.Raw[bus.MetadataKeyVoiceText] != "true" {
		return nil
	}
	duration, _ := strconv.ParseInt(inbound.Raw[bus.MetadataKeyVoiceDuration], 10, 64)
	return &providers.VoiceMessage{
		MessageID: inbound.MessageID, URL: inbound.Raw[bus.MetadataKeyVoiceURL], DurationMS: duration,
		Transcript: inbound.Raw[bus.MetadataKeyVoiceTranscript], Error: inbound.Raw[bus.MetadataKeyVoiceError],
	}
}

// A recording is transcribed once, including when it waited behind another
// turn. Empty/failed transcription is not a message for the reasoning model.
func (al *AgentLoop) transcribeRecordedVoice(ctx context.Context, msg bus.InboundMessage) bus.InboundMessage {
	if msg.Context.Raw[bus.MetadataKeyVoiceTranscript] != "" || failedRecordedVoice(msg) {
		return msg
	}
	result := bus.VoiceTranscript{RecordingID: msg.Context.Raw[bus.MetadataKeyVoiceID], MessageID: msg.MessageID}
	ref := msg.Context.Raw[bus.MetadataKeyVoiceMediaRef]
	store := al.currentMediaStore()
	var failure error
	if al.transcriber == nil || store == nil || ref == "" {
		failure = fmt.Errorf("speech-to-text is unavailable")
	} else if path, err := store.Resolve(ref); err != nil {
		failure = err
	} else {
		tctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		transcription, err := al.transcriber.Transcribe(tctx, path)
		cancel()
		if err != nil {
			failure = err
		} else if transcription != nil {
			result.Text, _ = voice.RecognizedSpeech(transcription.Text)
		}
	}
	if failure != nil {
		result.Error = "failed"
		logger.WarnCF("voice", "Voice message could not be transcribed", map[string]any{"error": failure.Error()})
	} else if result.Text == "" {
		result.Error = "no_speech"
	}
	msg.Context.Raw[bus.MetadataKeyVoiceTranscript] = result.Text
	msg.Context.Raw[bus.MetadataKeyVoiceError] = result.Error
	// The archive owns the audio. Never send it to the reasoning model in
	// addition to the transcript, or retry its STT while processing steering.
	kept := make([]string, 0, len(msg.Media))
	for _, candidate := range msg.Media {
		if candidate != ref {
			kept = append(kept, candidate)
		}
	}
	msg.Media = kept
	if result.Error == "" {
		if i := strings.LastIndex(msg.Content, "[voice]"); i >= 0 {
			msg.Content = msg.Content[:i] + "[voice: " + result.Text + "]" + msg.Content[i+len("[voice]"):]
		} else {
			msg.Content = strings.TrimSpace(msg.Content + "\n[voice: " + result.Text + "]")
		}
	}
	if cm := al.currentChannelManager(); cm != nil {
		if channel, ok := cm.GetChannel(msg.Channel); ok {
			if observer, ok := channel.(channels.VoiceTranscriptObserver); ok {
				if err := observer.VoiceTranscribed(ctx, msg.ChatID, result); err != nil {
					if errors.Is(err, os.ErrNotExist) {
						// The owner deleted this recording/session while STT was
						// running. Do not recreate its history or start new work.
						msg.Context.Raw[bus.MetadataKeyVoiceError] = "failed"
						return msg
					}
					logger.WarnCF("voice", "Could not update recorded message", map[string]any{"error": err.Error()})
				}
			}
		}
	}
	if result.Error != "" {
		// No agent turn will persist this message, but the recording and its
		// failure still belong in the user's session history.
		if agent, opts, err := al.messageTurnOptions(msg); err == nil {
			ensureSessionMetadata(agent.Sessions, opts.Dispatch.SessionKey, opts.Dispatch.SessionScope)
			voice := providers.Message{Role: "user", Content: msg.Content, Voice: recordedVoiceMetadata(&msg.Context)}
			if err := agent.Sessions.AddFullMessage(opts.Dispatch.SessionKey, voice); err != nil {
				logger.WarnCF("voice", "Could not save failed voice message", map[string]any{"error": err.Error()})
			}
		}
	}
	return msg
}
