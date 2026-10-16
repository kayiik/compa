package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/config"
)

func TestJournalAddRemoveAndReport(t *testing.T) {
	home := t.TempDir()
	t.Setenv(config.EnvHome, home)

	journalAdd(home, promptJournalEntry{ID: "a1", Kind: "approval", Channel: "web", ChatID: "chat-1", Summary: "exec: ls"})
	journalAdd(home, promptJournalEntry{ID: "q1", Kind: "question", Channel: "telegram", ChatID: "chat-2", Summary: "Color?"})
	if got := readJournal(home); len(got) != 2 {
		t.Fatalf("journal = %+v, want 2 entries", got)
	}
	// No arguments or answers are stored.
	data, _ := os.ReadFile(filepath.Join(home, "state", "pending-prompts.json"))
	for _, secret := range []string{"ls -la", "Red"} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("journal holds prompt content %q", secret)
		}
	}

	journalRemove(home, "a1")
	if got := readJournal(home); len(got) != 1 || got[0].ID != "q1" {
		t.Fatalf("journal = %+v, want only q1", got)
	}

	msgBus := bus.NewMessageBus()
	t.Cleanup(msgBus.Close)
	done := make(chan struct{})
	go func() { ReportRestartedPrompts(home, msgBus); close(done) }()
	select {
	case out := <-msgBus.OutboundChan():
		if out.Content != RestartedPromptNotice+"Color?" || out.ChatID != "chat-2" {
			t.Fatalf("notice = %+v", out)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no restart notice was posted")
	}
	<-done
	if got := readJournal(home); len(got) != 0 {
		t.Fatalf("journal = %+v, want it cleared", got)
	}
}
