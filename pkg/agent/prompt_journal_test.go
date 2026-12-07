package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/config"
)

func TestJournalAddRemoveAndReport(t *testing.T) {
	home := t.TempDir()
	t.Setenv(config.EnvHome, home)

	journalAdd(home, promptJournalEntry{ID: "a1", Kind: "approval", Channel: "telegram", ChatID: "chat-1", TopicID: "7", Summary: "Approval: exec"})
	journalAdd(home, promptJournalEntry{ID: "q1", Kind: "question", Channel: "telegram", ChatID: "chat-2", Summary: "Question: Color"})
	if got := readJournal(home); len(got) != 2 {
		t.Fatalf("journal = %+v, want 2 entries", got)
	}
	// Only IDs, kinds, chats and short labels are stored: no arguments,
	// answers or secrets.
	data, _ := os.ReadFile(filepath.Join(home, "state", "pending-prompts.json"))
	for _, secret := range []string{"ls -la", "Red", "sk-live", "token"} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("journal holds prompt content %q", secret)
		}
	}
	if runtime.GOOS != "windows" {
		if info, err := os.Stat(filepath.Join(home, "state", "pending-prompts.json")); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("journal mode = %v, %v; want owner-only", info.Mode(), err)
		}
	}

	journalRemove(home, "a1")
	if got := readJournal(home); len(got) != 1 || got[0].ID != "q1" {
		t.Fatalf("journal = %+v, want only q1", got)
	}

	msgBus := bus.NewMessageBus()
	t.Cleanup(msgBus.Close)
	done := make(chan struct{})
	go func() { ReportRestartedPrompts(home, msgBus, nil); close(done) }()
	select {
	case out := <-msgBus.OutboundChan():
		if out.Content != RestartedPromptNotice+"Question: Color" || out.ChatID != "chat-2" || out.Context.TopicID != "" {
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

func TestJournalConcurrentAddsKeepEveryEntry(t *testing.T) {
	home := t.TempDir()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			journalAdd(home, promptJournalEntry{ID: string(rune('a' + i)), Kind: "approval", Channel: "web", ChatID: "c", Summary: "Approval: exec"})
		}(i)
	}
	wg.Wait()
	if got := readJournal(home); len(got) != 8 {
		t.Fatalf("journal has %d entries, want 8", len(got))
	}
}

func TestJournalPrimesWebChatsInsteadOfPosting(t *testing.T) {
	home := t.TempDir()
	journalAdd(home, promptJournalEntry{ID: "a1", Kind: "approval", Channel: "web", ChatID: "chat-9", Summary: "Approval: exec"})

	msgBus := bus.NewMessageBus()
	t.Cleanup(msgBus.Close)
	primed := map[string]string{}
	ReportRestartedPrompts(home, msgBus, func(chatID, text string) {
		primed[chatID] = text
	})
	if got := primed["chat-9"]; got != RestartedPromptNotice+"Approval: exec" {
		t.Fatalf("primed = %q", got)
	}
	select {
	case out := <-msgBus.OutboundChan():
		t.Fatalf("a web notice was posted to the bus: %+v", out)
	default:
	}
}
