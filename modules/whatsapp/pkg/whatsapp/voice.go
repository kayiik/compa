package whatsapp

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/kayiik/compa/pkg/audio/tts"
	"github.com/kayiik/compa/pkg/logger"
)

type whatsappSender interface {
	IsConnected() bool
	GenerateMessageID() types.MessageID
	Upload(context.Context, []byte, whatsmeow.MediaType) (whatsmeow.UploadResponse, error)
	SendMessage(context.Context, types.JID, *waE2E.Message, ...whatsmeow.SendRequestExtra) (whatsmeow.SendResponse, error)
}

func (c *WhatsAppChannel) voiceReply(ctx context.Context, client whatsappSender, text string) (*waE2E.Message, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	stream, err := c.voiceReplies.Synthesize(ctx, text)
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	_, contentType, known := tts.StreamAudioMeta(stream)
	mediaType, _, _ := mime.ParseMediaType(contentType)
	if !known || (mediaType != "audio/ogg" && mediaType != "audio/opus") {
		c.voiceFormatWarning.Do(func() {
			logger.WarnCF("whatsapp", "Voice-note replies need Ogg Opus; this target returns another format", map[string]any{"content_type": contentType})
		})
		return nil, errVoiceFormat
	}
	data, err := io.ReadAll(io.LimitReader(stream, maxAttachmentBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxAttachmentBytes {
		return nil, fmt.Errorf("synthesized voice note is too large")
	}
	// The MIME type alone is not proof: Ogg can also carry Vorbis or FLAC.
	if !isOggOpus(data) {
		c.voiceFormatWarning.Do(func() { logger.WarnC("whatsapp", "Voice-note replies need Ogg Opus; the returned audio is not Opus") })
		return nil, errVoiceFormat
	}
	upload, err := client.Upload(ctx, data, whatsmeow.MediaAudio)
	if err != nil {
		return nil, fmt.Errorf("upload voice reply: %w", err)
	}
	return &waE2E.Message{AudioMessage: &waE2E.AudioMessage{
		Mimetype: proto.String("audio/ogg; codecs=opus"), PTT: proto.Bool(true),
		URL: &upload.URL, DirectPath: &upload.DirectPath, MediaKey: upload.MediaKey,
		FileEncSHA256: upload.FileEncSHA256, FileSHA256: upload.FileSHA256, FileLength: &upload.FileLength,
	}}, nil
}

var errVoiceFormat = fmt.Errorf("text-to-speech did not return Ogg Opus")

func isOggOpus(data []byte) bool {
	if len(data) < 28 || !bytes.Equal(data[:4], []byte("OggS")) || data[4] != 0 || data[5]&2 == 0 {
		return false
	}
	segments := int(data[26])
	start := 27 + segments
	if segments == 0 || len(data) < start {
		return false
	}
	packetSize := 0
	for _, size := range data[27:start] {
		packetSize += int(size)
		if size < 255 {
			return packetSize >= 19 && start+packetSize <= len(data) && bytes.Equal(data[start:start+8], []byte("OpusHead"))
		}
	}
	return false
}
