package history

import (
	"os"
	"testing"
	"time"

	"github.com/kayiik/compa/pkg/realtime"
	"github.com/kayiik/compa/pkg/session/callrecord"
)

func saveCall(t *testing.T, dir, id string, at time.Time) {
	t.Helper()
	store := callrecord.Store{Dir: dir}
	if err := store.Begin(id); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(callrecord.Record{ID: "call-" + id, SessionID: id, StartedAt: at, EndedAt: at.Add(time.Minute), DurationSeconds: 60, Confirmed: true, Reason: "owner", Captions: []callrecord.Caption{{Speaker: realtime.SpeakerUser, Text: "Call request", StartMS: 0, EndMS: 100}}}); err != nil {
		t.Fatal(err)
	}
}

func TestCallRecordsListAndRenderWithoutEnteringReasonerHistory(t *testing.T) {
	dir := t.TempDir()
	base := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC)
	historyPath := writeTestHistory(t, dir, "with-chat", base, `{"role":"user","content":"ordinary request"}`, `{"role":"assistant","content":"ordinary reply"}`)
	saveCall(t, dir, "with-chat", base.Add(time.Minute))
	saveCall(t, dir, "call-only", base.Add(3*time.Minute))
	reader := Reader{Dir: dir}
	items := reader.List(0, 2)
	if len(items) != 2 || items[0].ID != "call-only" || items[1].ID != "with-chat" || items[1].MessageCount != 3 {
		t.Fatalf("call session list: %+v", items)
	}
	detail, err := reader.Get("with-chat")
	if err != nil || len(detail.Messages) != 3 || detail.Messages[2].Call == nil || detail.Messages[2].Kind != "call" {
		t.Fatalf("call detail: %+v %v", detail, err)
	}
	data, err := os.ReadFile(historyPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "{\"role\":\"user\",\"content\":\"ordinary request\"}\n{\"role\":\"assistant\",\"content\":\"ordinary reply\"}\n" {
		t.Fatal("call captions were written into reasoner JSONL")
	}
	callOnly, err := reader.Get("call-only")
	if err != nil || len(callOnly.Messages) != 1 || callOnly.Messages[0].Call == nil {
		t.Fatal("call-only session unavailable")
	}
	if err := reader.Delete("call-only"); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Get("call-only"); err != ErrNotFound {
		t.Fatal("deleted call-only session remains")
	}
	if _, err := reader.Get("with-chat"); err != nil {
		t.Fatal("deletion crossed sessions")
	}
}
