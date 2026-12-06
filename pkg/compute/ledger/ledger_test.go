package ledger

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestControlLedgerCreatesVersionedDatabase(t *testing.T) {
	home := t.TempDir()
	l, err := Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if l.Path() != filepath.Join(home, controlDBName) {
		t.Fatalf("control DB path = %q", l.Path())
	}
	if _, err := os.Stat(l.Path()); err != nil {
		t.Fatalf("control DB missing: %v", err)
	}
}

func TestObjectiveProjectionRoundTrip(t *testing.T) {
	l, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	raw := []byte(`{"status":"active","turns":3}`)
	if err := l.SaveObjective("ana", raw); err != nil {
		t.Fatal(err)
	}
	got, found, err := l.LoadObjective("ana")
	if err != nil {
		t.Fatal(err)
	}
	if !found || string(got) != string(raw) {
		t.Fatalf("objective projection = %q, found=%v", got, found)
	}
}

func TestDeliveryIdempotencyClaimAndLeaseReconciliation(t *testing.T) {
	l, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	first, err := l.Enqueue("ana", "request-1", `{"message":"hello"}`)
	if err != nil {
		t.Fatal(err)
	}
	same, err := l.Enqueue("ana", "request-1", `{"message":"hello"}`)
	if err != nil {
		t.Fatal(err)
	}
	if same.DeliveryID != first.DeliveryID {
		t.Fatalf("idempotent replay got delivery %q, want %q", same.DeliveryID, first.DeliveryID)
	}
	if _, err := l.Enqueue("ana", "request-1", `{"message":"changed"}`); !errors.Is(err, ErrConflict) {
		t.Fatalf("changed idempotent payload error = %v", err)
	}

	claimed, err := l.Claim("ana", 10*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if claimed.State != "claimed" || claimed.AttemptID == "" || claimed.LeaseID == "" {
		t.Fatalf("claimed delivery = %+v", claimed)
	}
	time.Sleep(20 * time.Millisecond)
	reconciled, err := l.Reconcile(time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if reconciled != 1 {
		t.Fatalf("reconciled leases = %d, want 1", reconciled)
	}
	requeued, err := l.GetDelivery(claimed.DeliveryID)
	if err != nil {
		t.Fatal(err)
	}
	if requeued.State != "queued" || requeued.AttemptID != "" || requeued.Generation != claimed.Generation+1 {
		t.Fatalf("requeued delivery = %+v", requeued)
	}
	if err := l.Complete(claimed.DeliveryID, claimed.AttemptID, claimed.Generation, "stale"); !errors.Is(err, ErrStaleGeneration) {
		t.Fatalf("stale completion error = %v", err)
	}
	events, err := l.Events("ana", 0)
	if err != nil {
		t.Fatal(err)
	}
	foundReconcile := false
	for _, event := range events {
		if event.Type == "lease_reconciled" {
			foundReconcile = true
		}
	}
	if !foundReconcile {
		t.Fatalf("lease reconciliation event missing: %+v", events)
	}
}

func TestCompleteRequiresMatchingAttemptAndGeneration(t *testing.T) {
	l, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	d, err := l.Enqueue("ana", "request-2", "payload")
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := l.Claim("ana", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if claimed.DeliveryID != d.DeliveryID {
		t.Fatalf("claimed %q, want %q", claimed.DeliveryID, d.DeliveryID)
	}
	if err := l.Complete(claimed.DeliveryID, claimed.AttemptID, claimed.Generation+1, "wrong"); !errors.Is(err, ErrStaleGeneration) {
		t.Fatalf("wrong generation error = %v", err)
	}
	if err := l.Complete(claimed.DeliveryID, claimed.AttemptID, claimed.Generation, "done"); err != nil {
		t.Fatal(err)
	}
	got, err := l.GetDelivery(claimed.DeliveryID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != "terminal" {
		t.Fatalf("completed state = %q", got.State)
	}
	events, err := l.Events("ana", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) == 0 || !strings.Contains(events[len(events)-1].Payload, "done") {
		t.Fatalf("completion event missing: %+v", events)
	}
}

func TestEditCancelAndPause(t *testing.T) {
	l, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	d, err := l.Enqueue("ana", "request-edit", "first")
	if err != nil {
		t.Fatal(err)
	}
	edited, err := l.Edit(d.DeliveryID, d.Revision, "second")
	if err != nil {
		t.Fatal(err)
	}
	if edited.Revision != 2 || edited.Payload != "second" {
		t.Fatalf("edited delivery = %+v", edited)
	}
	canceled, err := l.Cancel(edited.DeliveryID, edited.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if canceled.State != "canceled" {
		t.Fatalf("canceled state = %q", canceled.State)
	}

	queued, err := l.Enqueue("ana", "request-pause", "payload")
	if err != nil {
		t.Fatal(err)
	}
	if err := l.PauseCompita("ana"); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Claim("ana", time.Minute); !errors.Is(err, ErrPaused) {
		t.Fatalf("paused claim error = %v", err)
	}
	if err := l.ResumeCompita("ana"); err != nil {
		t.Fatal(err)
	}
	claimed, err := l.Claim("ana", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if claimed.DeliveryID != queued.DeliveryID {
		t.Fatalf("resumed claimed %q, want %q", claimed.DeliveryID, queued.DeliveryID)
	}
}

func TestCompleteRejectsUnclaimedAndWrongAttempt(t *testing.T) {
	l, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	d, err := l.Enqueue("ana", "request-3", "payload")
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Complete(d.DeliveryID, "", 0, "x"); !errors.Is(err, ErrStaleGeneration) {
		t.Fatalf("unclaimed complete error = %v", err)
	}
	claimed, err := l.Claim("ana", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Complete(claimed.DeliveryID, "attempt:other", claimed.Generation, "x"); !errors.Is(err, ErrStaleGeneration) {
		t.Fatalf("wrong attempt error = %v", err)
	}
}

func TestOpenRejectsNewerSchema(t *testing.T) {
	home := t.TempDir()
	l, err := Open(home)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.db.Exec(`UPDATE control_meta SET value='99' WHERE key='schema_version'`); err != nil {
		t.Fatal(err)
	}
	l.Close()
	if _, err := Open(home); err == nil {
		t.Fatal("expected unsupported schema error")
	}
}

func TestArtifactsAndRemoteReceipts(t *testing.T) {
	l, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	first, err := l.RecordArtifact("ana", "report.txt", "digest-one", 11, "version one")
	if err != nil {
		t.Fatal(err)
	}
	same, err := l.RecordArtifact("ana", "report.txt", "digest-one", 11, "version one")
	if err != nil {
		t.Fatal(err)
	}
	if same.ReceiptID != first.ReceiptID || same.Revision != 1 {
		t.Fatalf("unchanged artifact = %+v first=%+v", same, first)
	}
	second, err := l.RecordArtifact("ana", "report.txt", "digest-two", 12, "version two")
	if err != nil {
		t.Fatal(err)
	}
	if second.Revision != 2 || second.Digest != "digest-two" {
		t.Fatalf("changed artifact = %+v", second)
	}

	newer, err := l.RecordRemoteReceipt("box", "job-1", 2, "new result", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := l.MarkRemoteSettled("box", "job-1"); err != nil {
		t.Fatal(err)
	}
	older, err := l.RecordRemoteReceipt("box", "job-1", 1, "stale result", "")
	if err != nil {
		t.Fatal(err)
	}
	if older.ReceiptID != newer.ReceiptID || older.Generation != 2 || older.Result != "new result" {
		t.Fatalf("stale remote receipt overwrote newer: %+v", older)
	}
	dup, err := l.RecordRemoteReceipt("box", "job-1", 2, "duplicate result", "")
	if err != nil {
		t.Fatal(err)
	}
	if dup.Result != "new result" || dup.State != "settled" {
		t.Fatalf("duplicate remote receipt replaced settled result: %+v", dup)
	}
}

func TestClaimIsFIFOWithMixedSubsecondTimestamps(t *testing.T) {
	l, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var ids []string
	for _, k := range []string{"a", "b", "c"} {
		d, err := l.Enqueue("ana", k, k)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, d.DeliveryID)
	}
	// Timestamps whose trailing zeros were trimmed sort wrongly as text.
	if _, err := l.db.Exec(`UPDATE deliveries SET created_at='2026-01-01T00:00:00Z' WHERE delivery_id=?`, ids[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := l.db.Exec(`UPDATE deliveries SET created_at='2026-01-01T00:00:00.5Z' WHERE delivery_id=?`, ids[1]); err != nil {
		t.Fatal(err)
	}
	for i, want := range ids {
		d, err := l.Claim("ana", time.Minute)
		if err != nil || d.DeliveryID != want {
			t.Fatalf("claim %d = %+v, %v; want %s", i, d, err, want)
		}
		if err := l.Complete(d.DeliveryID, d.AttemptID, d.Generation, "ok"); err != nil {
			t.Fatal(err)
		}
	}
}
