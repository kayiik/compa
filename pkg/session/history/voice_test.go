package history

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kayiik/compa/pkg/media"
	"github.com/kayiik/compa/pkg/providers"
)

func TestDeletingHistoryRemovesOnlyThatSessionsVoiceRecordings(t *testing.T) {
	dir := t.TempDir()
	archive := media.VoiceStore{Dir: filepath.Join(dir, "voice")}
	var wav bytes.Buffer
	for _, v := range []any{[]byte("RIFF"), uint32(38), []byte("WAVEfmt "), uint32(16), uint16(1), uint16(1),
		uint32(16_000), uint32(32_000), uint16(2), uint16(16), []byte("data"), uint32(2), uint16(0)} {
		if err := binary.Write(&wav, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	one, err := archive.Create("session-a", "client-1", wav.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	two, err := archive.Create("session-b", "client-2", wav.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	msg, err := json.Marshal(providers.Message{Role: "user", Content: "[voice: hello]", Voice: &providers.VoiceMessage{
		MessageID: "client-1", URL: one.URL(), Transcript: "hello",
	}})
	if err != nil {
		t.Fatal(err)
	}
	writeTestHistory(t, dir, "session-a", time.Now(), string(msg))
	reader := Reader{Dir: dir}
	detail, err := reader.Get("SESSION-A")
	if err != nil || len(detail.Messages) != 1 || detail.Messages[0].Voice == nil || detail.Messages[0].Voice.URL != one.URL() {
		t.Fatalf("voice history lost metadata: %+v, %v", detail, err)
	}
	if err := reader.Delete("SESSION-A"); err != nil {
		t.Fatal(err)
	}
	if _, err := archive.Load(one.ID); !os.IsNotExist(err) {
		t.Fatalf("deleted session's recording remains: %v", err)
	}
	if _, err := archive.Load(two.ID); err != nil {
		t.Fatalf("another session's recording was removed: %v", err)
	}
}
