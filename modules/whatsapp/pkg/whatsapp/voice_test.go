package whatsapp

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"

	"github.com/kayiik/compa/pkg/bus"
)

type voiceReplyAudio struct {
	io.ReadCloser
	contentType string
}

func (s *voiceReplyAudio) AudioFileMeta() (string, string) { return ".ogg", s.contentType }

type voiceReplyTTS struct {
	data        []byte
	contentType string
	err         error
	calls       int
}

func (*voiceReplyTTS) Name() string { return "fake-tts" }
func (s *voiceReplyTTS) Synthesize(context.Context, string) (io.ReadCloser, error) {
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	return &voiceReplyAudio{ReadCloser: io.NopCloser(bytes.NewReader(s.data)), contentType: s.contentType}, nil
}

type voiceReplyClient struct {
	sent   *waE2E.Message
	upload []byte
	media  whatsmeow.MediaType
	err    error
	to     types.JID
}

func (*voiceReplyClient) IsConnected() bool                  { return true }
func (*voiceReplyClient) GenerateMessageID() types.MessageID { return "voice-reply-1" }
func (c *voiceReplyClient) Upload(_ context.Context, data []byte, kind whatsmeow.MediaType) (whatsmeow.UploadResponse, error) {
	c.upload, c.media = data, kind
	return whatsmeow.UploadResponse{URL: "https://media.example.test/voice", DirectPath: "/voice", MediaKey: []byte("key"),
		FileEncSHA256: []byte("encrypted-hash"), FileSHA256: []byte("hash"), FileLength: uint64(len(data))}, c.err
}
func (c *voiceReplyClient) SendMessage(_ context.Context, to types.JID, msg *waE2E.Message, _ ...whatsmeow.SendRequestExtra) (whatsmeow.SendResponse, error) {
	c.sent, c.to = msg, to
	return whatsmeow.SendResponse{}, nil
}

func opusHeaderPage() []byte {
	data := make([]byte, 28+19)
	copy(data, "OggS")
	data[5], data[26], data[27] = 2, 1, 19
	copy(data[28:], "OpusHead")
	data[36], data[37] = 1, 1
	return data
}

func TestVoiceNoteReplyUploadsOpusAndBuildsAPTTMessage(t *testing.T) {
	ch, _, _ := newTestChannel(t, nil)
	ch.SetRunning(true)
	client := &voiceReplyClient{}
	ch.outbound = client
	tts := &voiceReplyTTS{data: opusHeaderPage(), contentType: "audio/ogg"}
	ch.voiceReplies = tts
	_, err := ch.Send(context.Background(), bus.OutboundMessage{ChatID: ownChat.String(), Content: "hello", Context: bus.InboundContext{
		Raw: map[string]string{bus.MetadataKeyVoiceNote: "true", "outbound_kind": "final"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	audio := client.sent.GetAudioMessage()
	if audio == nil || !audio.GetPTT() || audio.GetMimetype() != "audio/ogg; codecs=opus" ||
		audio.GetURL() != "https://media.example.test/voice" || audio.GetDirectPath() != "/voice" ||
		!bytes.Equal(audio.GetFileSHA256(), []byte("hash")) || audio.GetFileLength() != uint64(len(tts.data)) {
		t.Fatalf("voice message missing upload metadata: %+v", audio)
	}
	if client.media != whatsmeow.MediaAudio || !bytes.Equal(client.upload, tts.data) || !ch.sent.contains("voice-reply-1") {
		t.Fatal("audio was not uploaded or its echo was not suppressed")
	}
}

func TestVoiceNoteReplyFallsBackToTextForOtherFormatsAndFailures(t *testing.T) {
	for _, mode := range []string{"mp3", "vorbis", "tts-failure", "upload-failure", "off", "typed", "approval"} {
		t.Run(mode, func(t *testing.T) {
			ch, _, _ := newTestChannel(t, nil)
			ch.SetRunning(true)
			client := &voiceReplyClient{}
			ch.outbound = client
			tts := &voiceReplyTTS{data: opusHeaderPage(), contentType: "audio/ogg"}
			ch.voiceReplies = tts
			raw := map[string]string{bus.MetadataKeyVoiceNote: "true", "outbound_kind": "final"}
			switch mode {
			case "mp3":
				tts.contentType = "audio/mpeg"
			case "vorbis":
				tts.data = []byte("OggS, but not an Opus header")
			case "tts-failure":
				tts.err = errors.New("synthesis failed")
			case "upload-failure":
				client.err = errors.New("upload failed")
			case "off":
				ch.voiceReplies = nil
			case "typed":
				delete(raw, bus.MetadataKeyVoiceNote)
			case "approval":
				delete(raw, "outbound_kind")
			}
			_, err := ch.Send(context.Background(), bus.OutboundMessage{ChatID: ownChat.String(), Content: "text reply", Context: bus.InboundContext{Raw: raw}})
			if err != nil || client.sent.GetConversation() != "text reply" || client.sent.GetAudioMessage() != nil {
				t.Fatalf("text fallback missing: %+v, %v", client.sent, err)
			}
			if (mode == "off" || mode == "typed" || mode == "approval") && tts.calls != 0 {
				t.Fatal("a non-voice reply synthesized audio")
			}
		})
	}
}

func TestOnlyInboundPTTNotesMarkRepliesAsVoiceEligible(t *testing.T) {
	for _, ptt := range []bool{false, true} {
		ch, messageBus, _ := newTestChannel(t, nil)
		ch.handleMessage(event("note", ownChat, ownChat, true, &waE2E.Message{AudioMessage: &waE2E.AudioMessage{PTT: proto.Bool(ptt), Mimetype: proto.String("audio/ogg")}}), testOwnPhone, testOwnLID)
		inbound, ok := receive(t, messageBus)
		if !ok || (inbound.Context.Raw[bus.MetadataKeyVoiceNote] == "true") != ptt {
			t.Fatalf("PTT %v: %+v, published=%v", ptt, inbound, ok)
		}
	}
}
