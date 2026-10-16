package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"github.com/kayiik/compa/pkg/bus"
	"github.com/kayiik/compa/pkg/fileutil"
)

// promptJournalEntry is one operator prompt that was waiting when its process
// ended. Only its ID, kind, chat and a short label are kept: no arguments,
// answers or secrets.
type promptJournalEntry struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"` // "approval" or "question"
	Channel string `json:"channel"`
	ChatID  string `json:"chat_id"`
	TopicID string `json:"topic_id,omitempty"`
	Summary string `json:"summary"`
}

// journalMu serializes the journal's read-modify-write: prompts are asked
// from several turns at once.
var journalMu sync.Mutex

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
	// Owner-only: a summary names the tool or question, and must not be
	// readable by other users of the machine.
	_ = fileutil.WriteFileAtomic(journalPath(home), data, 0o600)
}

// journalAdd records a waiting prompt.
func journalAdd(home string, entry promptJournalEntry) {
	journalMu.Lock()
	defer journalMu.Unlock()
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
	journalMu.Lock()
	defer journalMu.Unlock()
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

// takeJournal reads the waiting prompts and forgets them, so each is reported
// once.
func takeJournal(home string) []promptJournalEntry {
	journalMu.Lock()
	defer journalMu.Unlock()
	entries := readJournal(home)
	writeJournal(home, nil)
	return entries
}

// RestartedPromptNotice is what the owner is told for a prompt that waited
// when Compa last stopped.
const RestartedPromptNotice = "Compa restarted, so this was cancelled: "

// ReportRestartedPrompts posts one notice per prompt the previous run left
// waiting. Call it once the channels run. Prompts of the web chat are handed
// to prime instead: with no socket open at startup, a bus message would be
// lost, so the web channel replays them when the session reconnects.
func ReportRestartedPrompts(home string, msgBus *bus.MessageBus, prime func(chatID, text string)) {
	entries := takeJournal(home)
	if msgBus == nil {
		return
	}
	for _, e := range entries {
		if e.Channel == "" || e.ChatID == "" {
			continue
		}
		outCtx := bus.NewOutboundContext(e.Channel, e.ChatID, "")
		outCtx.TopicID = e.TopicID
		if e.Channel == "web" && prime != nil {
			prime(e.ChatID, RestartedPromptNotice+e.Summary)
			continue
		}
		_ = msgBus.PublishOutbound(context.Background(), bus.OutboundMessage{Context: outCtx, Content: RestartedPromptNotice + e.Summary})
	}
}
