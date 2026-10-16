package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/fileutil"
)

// promptJournalEntry is one operator prompt that was waiting when its process
// ended. Only its ID, kind, chat and summary are kept: no arguments, answers
// or secrets.
type promptJournalEntry struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"` // "approval" or "question"
	Channel string `json:"channel"`
	ChatID  string `json:"chat_id"`
	Summary string `json:"summary"`
}

// journalPath is where the waiting prompts are recorded.
func journalPath(home string) string {
	return filepath.Join(home, "state", "pending-prompts.json")
}

func readJournal(home string) []promptJournalEntry {
	data, err := os.ReadFile(journalPath(home))
	if err != nil || len(data) == 0 {
		return nil
	}
	var entries []promptJournalEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil
	}
	return entries
}

func writeJournal(home string, entries []promptJournalEntry) {
	if err := os.MkdirAll(filepath.Dir(journalPath(home)), 0o755); err != nil {
		return
	}
	data, err := json.Marshal(entries)
	if err != nil {
		return
	}
	_ = fileutil.WriteFileAtomic(journalPath(home), data, 0o644)
}

// journalAdd records a waiting prompt.
func journalAdd(home string, entry promptJournalEntry) {
	entries := readJournal(home)
	for i, e := range entries {
		if e.ID == entry.ID {
			entries[i] = entry
			writeJournal(home, entries)
			return
		}
	}
	writeJournal(home, append(entries, entry))
}

// journalRemove forgets a resolved prompt.
func journalRemove(home, id string) {
	entries := readJournal(home)
	kept := entries[:0:0]
	for _, e := range entries {
		if e.ID != id {
			kept = append(kept, e)
		}
	}
	if len(kept) != len(entries) {
		writeJournal(home, kept)
	}
}

// RestartedPromptNotice is what the owner is told for a prompt that waited
// when Compa last stopped.
const RestartedPromptNotice = "Compa restarted, so this was cancelled: "

// ReportRestartedPrompts posts one notice per prompt the previous run left
// waiting, then forgets them. Call it once the channels run.
func ReportRestartedPrompts(home string, msgBus *bus.MessageBus) {
	entries := readJournal(home)
	if len(entries) == 0 || msgBus == nil {
		return
	}
	for _, e := range entries {
		if e.Channel == "" || e.ChatID == "" {
			continue
		}
		outCtx := bus.NewOutboundContext(e.Channel, e.ChatID, "")
		_ = msgBus.PublishOutbound(context.Background(), bus.OutboundMessage{Context: outCtx, Content: RestartedPromptNotice + e.Summary})
	}
	writeJournal(home, nil)
}
