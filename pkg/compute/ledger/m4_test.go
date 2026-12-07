package ledger

import (
	"errors"
	"testing"
)

func TestRoomHandoffRejectsCyclesAndHopLimit(t *testing.T) {
	l, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	room, err := l.CreateRoom("Release room", "ana", []string{"ana", "bo", "cy"})
	if err != nil {
		t.Fatal(err)
	}
	if room.Status != "active" || room.LeadCompitaID != "ana" {
		t.Fatalf("room = %+v", room)
	}

	if _, err := l.HandoffRoom(room.RoomID, "ana", "bo", "report.md", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := l.HandoffRoom(room.RoomID, "bo", "cy", "report.md", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := l.HandoffRoom(room.RoomID, "cy", "bo", "report.md", 1); err == nil {
		t.Fatal("cycle handoff was accepted")
	}

	members := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"}
	linearRoom, err := l.CreateRoom("Linear room", "a", members)
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 8; i++ {
		if _, err := l.HandoffRoom(linearRoom.RoomID, members[i-1], members[i], "report.md", 1); err != nil {
			t.Fatalf("handoff hop %d failed: %v", i, err)
		}
	}
	if _, err := l.HandoffRoom(linearRoom.RoomID, "i", "j", "report.md", 1); !errors.Is(err, ErrRoomHopLimit) {
		t.Fatalf("ninth hop error = %v, want ErrRoomHopLimit", err)
	}
}

func TestRoomArchiveReassignAndRestore(t *testing.T) {
	l, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	room, err := l.CreateRoom("Ops room", "ana", []string{"ana", "bo"})
	if err != nil {
		t.Fatal(err)
	}
	if err := l.ReassignRoomLead(room.RoomID, "bo"); err != nil {
		t.Fatal(err)
	}
	got, err := l.GetRoom(room.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	if got.LeadCompitaID != "bo" {
		t.Fatalf("lead = %q, want bo", got.LeadCompitaID)
	}
	if err := l.ArchiveRoom(room.RoomID); err != nil {
		t.Fatal(err)
	}
	if _, err := l.HandoffRoom(room.RoomID, "bo", "ana", "report.md", 1); err == nil {
		t.Fatal("handoff on an archived room was accepted")
	}
	if err := l.RestoreRoom(room.RoomID); err != nil {
		t.Fatal(err)
	}
}

func TestPlaybookValidationAndPinnedRun(t *testing.T) {
	l, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	steps := []PlaybookStep{
		{Type: "compita", CompitaID: "ana", Prompt: "collect"},
		{Type: "reviewer", CompitaID: "bo", Prompt: "review"},
		{Type: "approval", Prompt: "owner approval"},
		{Type: "artifact", Artifact: "release.md"},
	}
	playbook, err := l.CreatePlaybook("Release", steps)
	if err != nil {
		t.Fatal(err)
	}
	if playbook.Version != 1 || len(playbook.Steps) != 4 {
		t.Fatalf("playbook = %+v", playbook)
	}

	run, err := l.StartPlaybookRun(playbook.PlaybookID, "manual", "owner")
	if err != nil {
		t.Fatal(err)
	}
	if run.PlaybookVersion != 1 || run.CurrentStep != 0 || run.Status != "running" {
		t.Fatalf("run = %+v", run)
	}
	run, err = l.AdvancePlaybookRun(run.RunID, "artifact:release.md")
	if err != nil {
		t.Fatal(err)
	}
	if run.CurrentStep != 1 {
		t.Fatalf("current step = %d, want 1", run.CurrentStep)
	}
	run, err = l.AdvancePlaybookRun(run.RunID, "ok")
	if err != nil || run.CurrentStep != 2 {
		t.Fatalf("reviewer advance = %+v, %v", run, err)
	}
	if _, err := l.AdvancePlaybookRun(run.RunID, "completed"); !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("approval step advance error = %v, want ErrApprovalRequired", err)
	}
	run, err = l.AdvancePlaybookRun(run.RunID, "approved")
	if err != nil || run.CurrentStep != 3 {
		t.Fatalf("approved advance = %+v, %v", run, err)
	}
	if err := l.ArchivePlaybook(playbook.PlaybookID); err != nil {
		t.Fatal(err)
	}
	if _, err := l.StartPlaybookRun(playbook.PlaybookID, "manual", "owner"); !errors.Is(err, ErrPlaybookNotFound) {
		t.Fatalf("archived playbook run error = %v", err)
	}

	tooMany := make([]PlaybookStep, 9)
	for i := range tooMany {
		tooMany[i] = PlaybookStep{Type: "compita", CompitaID: "ana", Prompt: "step"}
	}
	if _, err := l.CreatePlaybook("Too many", tooMany); !errors.Is(err, ErrInvalidPlaybook) {
		t.Fatalf("nine-step playbook error = %v", err)
	}
}
