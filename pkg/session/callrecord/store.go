// Package callrecord stores owner-visible captions separately from agent history.
package callrecord

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kayiik/compa/pkg/realtime"
)

const maxRecordBytes = 8 << 20

var (
	recordID    = regexp.MustCompile(`^call-[A-Za-z0-9_-]{1,180}$`)
	sessionHash = regexp.MustCompile(`^[a-f0-9]{64}$`)
	storageMu   sync.Mutex
)

type Caption struct {
	Speaker realtime.Speaker `json:"speaker"`
	Text    string           `json:"text"`
	StartMS int64            `json:"start_ms"`
	EndMS   int64            `json:"end_ms"`
}

type Record struct {
	ID              string              `json:"id"`
	SessionID       string              `json:"session_id"`
	StartedAt       time.Time           `json:"started_at"`
	EndedAt         time.Time           `json:"ended_at"`
	DurationSeconds float64             `json:"duration_s"`
	UsageSeconds    float64             `json:"usage_s"`
	Confirmed       bool                `json:"confirmed"`
	Reason          string              `json:"reason"`
	Provider        string              `json:"provider"`
	Model           string              `json:"model"`
	Captions        []Caption           `json:"captions"`
	TaskIDs         []string            `json:"task_ids"`
	Tokens          realtime.TokenUsage `json:"tokens,omitzero"`
}

type Summary struct {
	SessionID string    `json:"session_id"`
	Created   time.Time `json:"created"`
	Updated   time.Time `json:"updated"`
	Count     int       `json:"count"`
	Preview   string    `json:"preview"`
}

type Store struct{ Dir string } // selected agent's sessions directory

func hash(id string) string {
	value := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(id))))
	return hex.EncodeToString(value[:])
}

func (s Store) open(create bool) (*os.Root, error) {
	if s.Dir == "" {
		return nil, errors.New("call records: storage unavailable")
	}
	if create {
		if err := os.MkdirAll(s.Dir, 0o700); err != nil {
			return nil, err
		}
	}
	parent, err := os.OpenRoot(s.Dir)
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	if create {
		if err := parent.MkdirAll("calls", 0o700); err != nil {
			return nil, err
		}
	}
	return parent.OpenRoot("calls")
}

func (s Store) Begin(sessionID string) error {
	if strings.TrimSpace(sessionID) == "" || len(sessionID) > 200 {
		return errors.New("call records: invalid session")
	}
	storageMu.Lock()
	defer storageMu.Unlock()
	root, err := s.open(true)
	if err != nil {
		return err
	}
	defer root.Close()
	dir := hash(sessionID)
	if _, err := root.Stat(dir + ".deleted"); err == nil {
		return os.ErrNotExist
	} else if !os.IsNotExist(err) {
		return err
	}
	return root.MkdirAll(dir, 0o700)
}

func (r Record) validate() error {
	if !recordID.MatchString(r.ID) || strings.TrimSpace(r.SessionID) == "" || len(r.SessionID) > 200 || r.StartedAt.IsZero() || r.EndedAt.Before(r.StartedAt) || r.DurationSeconds < 0 || math.IsNaN(r.DurationSeconds) || math.IsInf(r.DurationSeconds, 0) || r.UsageSeconds < 0 || math.IsNaN(r.UsageSeconds) || math.IsInf(r.UsageSeconds, 0) || len(r.Captions) > 65536 || len(r.TaskIDs) > 1024 {
		return errors.New("call records: invalid record")
	}
	bytes := 0
	for _, caption := range r.Captions {
		bytes += len(caption.Text)
		if bytes > 1<<20 || len(caption.Text) > 8192 || caption.StartMS < 0 || caption.EndMS < caption.StartMS || caption.Speaker != realtime.SpeakerUser && caption.Speaker != realtime.SpeakerAssistant {
			return errors.New("call records: invalid captions")
		}
	}
	return nil
}

func writeJSON(root *os.Root, name string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(data) > maxRecordBytes {
		return errors.New("call records: record limit reached")
	}
	tmp := name + "-" + rand.Text() + ".tmp"
	defer func() { _ = root.Remove(tmp) }()
	if err := root.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return root.Rename(tmp, name)
}

// Save never creates a directory: deletion can remove it during an active call
// without a late close recreating captions. The parent tombstone also fences Begin.
func (s Store) Save(record Record) error {
	if err := record.validate(); err != nil {
		return err
	}
	storageMu.Lock()
	defer storageMu.Unlock()
	root, err := s.open(false)
	if err != nil {
		return err
	}
	defer root.Close()
	dir := hash(record.SessionID)
	if _, err := root.Stat(dir + ".deleted"); err == nil {
		return os.ErrNotExist
	} else if !os.IsNotExist(err) {
		return err
	}
	child, err := root.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer child.Close()
	summary := Summary{SessionID: record.SessionID, Created: record.StartedAt, Updated: record.EndedAt}
	if data, err := child.ReadFile("summary.json"); err == nil {
		_ = json.Unmarshal(data, &summary)
	}
	if _, err := child.Stat(record.ID + ".json"); os.IsNotExist(err) {
		summary.Count++
	}
	if err := writeJSON(child, record.ID+".json", record); err != nil {
		return err
	}
	if record.StartedAt.Before(summary.Created) {
		summary.Created = record.StartedAt
	}
	if record.EndedAt.After(summary.Updated) {
		summary.Updated = record.EndedAt
	}
	if summary.Preview == "" {
		for _, caption := range record.Captions {
			if caption.Speaker == realtime.SpeakerUser && strings.TrimSpace(caption.Text) != "" {
				text := []rune(strings.TrimSpace(caption.Text))
				summary.Preview = string(text[:min(60, len(text))])
				break
			}
		}
	}
	if summary.Preview == "" {
		summary.Preview = "Voice call"
	}
	return writeJSON(child, "summary.json", summary)
}

func readRecord(root *os.Root, name string) (Record, error) {
	file, err := root.Open(name)
	if err != nil {
		return Record{}, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxRecordBytes+1))
	if err != nil {
		return Record{}, err
	}
	if len(data) > maxRecordBytes {
		return Record{}, errors.New("call records: oversized record")
	}
	var record Record
	if err := json.Unmarshal(data, &record); err != nil {
		return Record{}, err
	}
	if record.ID+".json" != name {
		return Record{}, errors.New("call records: record id mismatch")
	}
	return record, record.validate()
}

func (s Store) Load(sessionID string) ([]Record, error) {
	root, err := s.open(false)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dir := hash(sessionID)
	if _, err := root.Stat(dir + ".deleted"); err == nil {
		return nil, os.ErrNotExist
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	child, err := root.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer child.Close()
	file, err := child.Open(".")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	entries, err := file.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	var records []Record
	for _, entry := range entries {
		if entry.IsDir() || !recordID.MatchString(strings.TrimSuffix(entry.Name(), ".json")) || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		record, err := readRecord(child, entry.Name())
		if err != nil {
			return nil, err
		}
		if !strings.EqualFold(record.SessionID, sessionID) {
			return nil, errors.New("call records: session mismatch")
		}
		records = append(records, record)
	}
	sort.Slice(records, func(i, j int) bool { return records[i].StartedAt.Before(records[j].StartedAt) })
	return records, nil
}

func (s Store) Summaries() []Summary {
	root, err := s.open(false)
	if err != nil {
		return nil
	}
	defer root.Close()
	file, err := root.Open(".")
	if err != nil {
		return nil
	}
	defer file.Close()
	entries, err := file.ReadDir(-1)
	if err != nil {
		return nil
	}
	var summaries []Summary
	for _, entry := range entries {
		if !entry.IsDir() || !sessionHash.MatchString(entry.Name()) {
			continue
		}
		if _, err := root.Stat(entry.Name() + ".deleted"); err == nil {
			continue
		}
		data, err := root.ReadFile(filepath.Join(entry.Name(), "summary.json"))
		if err != nil {
			continue
		}
		var summary Summary
		if json.Unmarshal(data, &summary) == nil && hash(summary.SessionID) == entry.Name() && summary.Count > 0 {
			summaries = append(summaries, summary)
		}
	}
	return summaries
}

func (s Store) HasSession(sessionID string) bool {
	root, err := s.open(false)
	if err != nil {
		return false
	}
	defer root.Close()
	dir := hash(sessionID)
	if _, err := root.Stat(dir + ".deleted"); err == nil {
		return false
	}
	info, err := root.Stat(dir)
	return err == nil && info.IsDir()
}

func (s Store) DeleteSession(sessionID string) error {
	storageMu.Lock()
	defer storageMu.Unlock()
	root, err := s.open(true)
	if err != nil {
		return err
	}
	defer root.Close()
	dir := hash(sessionID)
	if err := root.WriteFile(dir+".deleted", []byte("deleted\n"), 0o600); err != nil {
		return err
	}
	return root.RemoveAll(dir)
}
