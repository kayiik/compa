package callrecord

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kayiik/compa/pkg/realtime"
)

func record(sessionID, id string) Record {
	start := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC)
	return Record{ID: id, SessionID: sessionID, StartedAt: start, EndedAt: start.Add(time.Minute), DurationSeconds: 60, Reason: "owner", Confirmed: true, Captions: []Caption{{Speaker: realtime.SpeakerUser, Text: "Check the plan", StartMS: 0, EndMS: 100}}, TaskIDs: []string{"d1"}}
}

func TestRecordIsPrivateDurableIdempotentAndSessionOwned(t *testing.T) {
	dir := t.TempDir()
	store := Store{Dir: dir}
	for _, id := range []string{"first", "second"} {
		if err := store.Begin(id); err != nil {
			t.Fatal(err)
		}
	}
	first := record("first", "call-1")
	if err := store.Save(first); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(first); err != nil {
		t.Fatal(err)
	}
	if err := store.Save(record("second", "call-2")); err != nil {
		t.Fatal(err)
	}
	loaded, err := (Store{Dir: dir}).Load("first")
	if err != nil || len(loaded) != 1 || loaded[0].Captions[0].Text != "Check the plan" {
		t.Fatalf("restart load: %+v %v", loaded, err)
	}
	if summaries := store.Summaries(); len(summaries) != 2 || summaries[0].Count != 1 || summaries[1].Count != 1 {
		t.Fatalf("idempotent count: %+v", summaries)
	}
	if err := store.DeleteSession("first"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load("first"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("deleted transcript remains readable")
	}
	if err := store.Save(first); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("late call close recreated deleted captions")
	}
	if err := store.Begin("first"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("late/retried call resurrected a deleted session")
	}
	if records, err := store.Load("second"); err != nil || len(records) != 1 {
		t.Fatal("deleting one session removed another")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "calls" {
		t.Fatal("call record leaked into agent history files")
	}
	if _, err := os.Stat(filepath.Join(dir, "calls", hash("first"), "call-1.json")); !os.IsNotExist(err) {
		t.Fatal("private caption file survived deletion")
	}
}

func TestMalformedRecordAndPathCannotEscapeStorage(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	if err := store.Begin("session"); err != nil {
		t.Fatal(err)
	}
	invalid := record("session", "../../outside")
	if err := store.Save(invalid); err == nil {
		t.Fatal("caller-chosen path accepted")
	}
	invalid = record("session", "call-1")
	invalid.Captions[0].EndMS = -1
	if err := store.Save(invalid); err == nil {
		t.Fatal("malformed transcript accepted")
	}
}
