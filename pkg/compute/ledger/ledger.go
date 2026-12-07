package ledger

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const (
	sqliteDriver  = "sqlite"
	schemaVersion = "1"
	controlDBName = "control.db"
)

var (
	ErrConflict            = errors.New("ledger: idempotency key already has different payload")
	ErrNoDelivery          = errors.New("ledger: no queued delivery")
	ErrStaleGeneration     = errors.New("ledger: stale generation")
	ErrDeliveryClaimed     = errors.New("ledger: delivery has already been claimed")
	ErrPaused              = errors.New("ledger: Compita delivery inbox is paused")
	ErrActiveTurn          = errors.New("ledger: Compita already has an active turn")
	ErrRevision            = errors.New("ledger: delivery revision is stale")
	ErrRoomNotFound        = errors.New("ledger: no such room")
	ErrRoomCycle           = errors.New("ledger: room handoff cycle")
	ErrRoomHopLimit        = errors.New("ledger: room handoff hop limit")
	ErrInvalidPlaybook     = errors.New("ledger: invalid playbook")
	ErrPlaybookNotFound    = errors.New("ledger: no such playbook")
	ErrPlaybookRunNotFound = errors.New("ledger: no such playbook run")
	ErrRoutineNotFound     = errors.New("ledger: no such routine")
	ErrConnectorNotFound   = errors.New("ledger: no such connector")
	ErrApprovalRequired    = errors.New("ledger: playbook step requires owner approval")
)

type Delivery struct {
	DeliveryID     string
	CompitaID      string
	Payload        string
	PayloadHash    string
	IdempotencyKey string
	Revision       int
	Generation     int
	State          string
	AttemptID      string
	LeaseID        string
	LeaseUntil     time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type Event struct {
	ID         int64
	DeliveryID string
	CompitaID  string
	AttemptID  string
	Type       string
	Payload    string
	Generation int
	CreatedAt  time.Time
}

type Artifact struct {
	ReceiptID string
	CompitaID string
	Path      string
	Digest    string
	Size      int64
	Revision  int
	Preview   string
	CreatedAt time.Time
}

type RemoteReceipt struct {
	ReceiptID  string
	ComputeID  string
	JobID      string
	Generation int
	Result     string
	Error      string
	State      string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

type ApprovalReceipt struct {
	ReceiptID string
	CompitaID string
	Origin    string
	Tool      string
	Decision  string
	Execution string
	Reason    string
	CreatedAt time.Time
}

type MemoryFact struct {
	ID         int64
	Scope      string
	Fact       string
	Provenance string
	CreatedAt  time.Time
}

type Room struct {
	RoomID        string    `json:"room_id"`
	Name          string    `json:"name"`
	LeadCompitaID string    `json:"lead_compita_id"`
	Status        string    `json:"status"`
	Members       []string  `json:"members"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type RoomHandoff struct {
	HandoffID     string    `json:"handoff_id"`
	RoomID        string    `json:"room_id"`
	FromCompitaID string    `json:"from_compita_id"`
	ToCompitaID   string    `json:"to_compita_id"`
	ArtifactPath  string    `json:"artifact_path"`
	Revision      int       `json:"revision"`
	Hops          int       `json:"hops"`
	CreatedAt     time.Time `json:"created_at"`
}

type PlaybookStep struct {
	Type      string `json:"type"`
	CompitaID string `json:"compita_id,omitempty"`
	Prompt    string `json:"prompt,omitempty"`
	Artifact  string `json:"artifact,omitempty"`
}

type Playbook struct {
	PlaybookID string         `json:"playbook_id"`
	Name       string         `json:"name"`
	Version    int            `json:"version"`
	Steps      []PlaybookStep `json:"steps"`
	Status     string         `json:"status"`
	CreatedAt  time.Time      `json:"created_at"`
	UpdatedAt  time.Time      `json:"updated_at"`
}

type PlaybookRun struct {
	RunID           string    `json:"run_id"`
	PlaybookID      string    `json:"playbook_id"`
	PlaybookVersion int       `json:"playbook_version"`
	Trigger         string    `json:"trigger"`
	Owner           string    `json:"owner"`
	Status          string    `json:"status"`
	CurrentStep     int       `json:"current_step"`
	ArtifactOutput  string    `json:"artifact_output"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type Routine struct {
	RoutineID    string    `json:"routine_id"`
	Name         string    `json:"name"`
	SkillName    string    `json:"skill_name"`
	SkillVersion int       `json:"skill_version"`
	Enabled      bool      `json:"enabled"`
	Trigger      string    `json:"trigger"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type Connector struct {
	ConnectorID string    `json:"connector_id"`
	CompitaID   string    `json:"compita_id"`
	Kind        string    `json:"kind"`
	ReadOnly    bool      `json:"read_only"`
	Status      string    `json:"status"`
	ConfigJSON  string    `json:"config_json"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type Ledger struct {
	db   *sql.DB
	path string
}

func Open(home string) (*Ledger, error) {
	if home == "" {
		return nil, errors.New("ledger: Compa home is required")
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, fmt.Errorf("ledger: create home: %w", err)
	}
	path := filepath.Join(home, controlDBName)
	dsn := "file:" + filepath.ToSlash(path) +
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open(sqliteDriver, dsn)
	if err != nil {
		return nil, fmt.Errorf("ledger: open: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("ledger: ping: %w", err)
	}
	l := &Ledger{db: db, path: path}
	if err := l.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return l, nil
}

func (l *Ledger) Close() error {
	if l == nil || l.db == nil {
		return nil
	}
	return l.db.Close()
}

func (l *Ledger) Path() string {
	if l == nil {
		return ""
	}
	return l.path
}

func (l *Ledger) migrate() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS control_meta (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS objectives (
			compita_id TEXT PRIMARY KEY,
			objective_json TEXT NOT NULL,
			migrated_from TEXT,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS memories (
			memory_id INTEGER PRIMARY KEY AUTOINCREMENT,
			scope TEXT NOT NULL,
			fact TEXT NOT NULL,
			provenance TEXT NOT NULL,
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS compita_pauses (
			compita_id TEXT PRIMARY KEY,
			state TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS artifacts (
			receipt_id TEXT PRIMARY KEY,
			compita_id TEXT NOT NULL,
			path TEXT NOT NULL,
			digest TEXT NOT NULL,
			size INTEGER NOT NULL,
			revision INTEGER NOT NULL,
			preview TEXT,
			created_at TEXT NOT NULL,
			UNIQUE(compita_id,path,revision)
		)`,
		`CREATE TABLE IF NOT EXISTS remote_receipts (
			receipt_id TEXT PRIMARY KEY,
			compute_id TEXT NOT NULL,
			job_id TEXT NOT NULL,
			generation INTEGER NOT NULL DEFAULT 0,
			result TEXT,
			error TEXT,
			state TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			UNIQUE(compute_id,job_id)
		)`,
		`CREATE TABLE IF NOT EXISTS approval_receipts (
			receipt_id TEXT PRIMARY KEY,
			compita_id TEXT,
			origin TEXT NOT NULL,
			tool TEXT NOT NULL,
			decision TEXT NOT NULL,
			execution TEXT NOT NULL,
			reason TEXT,
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS rooms (
			room_id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			lead_compita_id TEXT NOT NULL,
			status TEXT NOT NULL,
			members_json TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS room_handoffs (
			handoff_id TEXT PRIMARY KEY,
			room_id TEXT NOT NULL,
			from_compita_id TEXT NOT NULL,
			to_compita_id TEXT NOT NULL,
			artifact_path TEXT NOT NULL,
			revision INTEGER NOT NULL,
			hops INTEGER NOT NULL,
			path_json TEXT NOT NULL,
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS playbooks (
			playbook_id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			version INTEGER NOT NULL,
			steps_json TEXT NOT NULL,
			status TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS playbook_runs (
			run_id TEXT PRIMARY KEY,
			playbook_id TEXT NOT NULL,
			playbook_version INTEGER NOT NULL,
			trigger TEXT NOT NULL,
			owner TEXT NOT NULL,
			status TEXT NOT NULL,
			current_step INTEGER NOT NULL,
			artifact_output TEXT,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS routines (
			routine_id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			skill_name TEXT NOT NULL,
			skill_version INTEGER NOT NULL,
			enabled INTEGER NOT NULL,
			trigger TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS connectors (
			connector_id TEXT PRIMARY KEY,
			compita_id TEXT NOT NULL,
			kind TEXT NOT NULL,
			read_only INTEGER NOT NULL,
			status TEXT NOT NULL,
			config_json TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			UNIQUE(compita_id,kind)
		)`,
		`CREATE TABLE IF NOT EXISTS deliveries (
			delivery_id TEXT PRIMARY KEY,
			compita_id TEXT NOT NULL,
			payload TEXT NOT NULL,
			payload_hash TEXT NOT NULL,
			idempotency_key TEXT NOT NULL,
			revision INTEGER NOT NULL DEFAULT 1,
			generation INTEGER NOT NULL DEFAULT 0,
			state TEXT NOT NULL,
			attempt_id TEXT,
			lease_id TEXT,
			lease_until TEXT,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			UNIQUE(compita_id, idempotency_key)
		)`,
		`CREATE TABLE IF NOT EXISTS attempts (
			attempt_id TEXT PRIMARY KEY,
			delivery_id TEXT NOT NULL,
			compita_id TEXT NOT NULL,
			generation INTEGER NOT NULL,
			lease_id TEXT,
			state TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS leases (
			lease_id TEXT PRIMARY KEY,
			delivery_id TEXT NOT NULL,
			compita_id TEXT NOT NULL,
			attempt_id TEXT NOT NULL,
			generation INTEGER NOT NULL,
			lease_until TEXT NOT NULL,
			state TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS ledger_events (
			event_id INTEGER PRIMARY KEY AUTOINCREMENT,
			delivery_id TEXT,
			compita_id TEXT,
			attempt_id TEXT,
			event_type TEXT NOT NULL,
			payload TEXT,
			generation INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS deliveries_compita_state_created
			ON deliveries(compita_id, state, created_at)`,
		`CREATE INDEX IF NOT EXISTS attempts_delivery
			ON attempts(delivery_id, created_at)`,
		`CREATE INDEX IF NOT EXISTS leases_state_until
			ON leases(state, lease_until)`,
		`CREATE INDEX IF NOT EXISTS ledger_events_delivery
			ON ledger_events(delivery_id, event_id)`,
		`CREATE INDEX IF NOT EXISTS artifacts_compita_path
			ON artifacts(compita_id,path,revision)`,
		`CREATE INDEX IF NOT EXISTS remote_receipts_compute_job
			ON remote_receipts(compute_id,job_id)`,
	}
	tx, err := l.db.Begin()
	if err != nil {
		return fmt.Errorf("ledger: begin migration: %w", err)
	}
	for _, stmt := range stmts {
		if _, err := tx.Exec(stmt); err != nil {
			tx.Rollback()
			return fmt.Errorf("ledger: migrate: %w", err)
		}
	}
	var existing string
	switch err := tx.QueryRow(`SELECT value FROM control_meta WHERE key='schema_version'`).Scan(&existing); {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		tx.Rollback()
		return fmt.Errorf("ledger: read schema version: %w", err)
	case existing != schemaVersion:
		tx.Rollback()
		return fmt.Errorf("ledger: unsupported schema version %q", existing)
	}
	if _, err := tx.Exec(
		`INSERT INTO control_meta(key,value) VALUES('schema_version',?)
		 ON CONFLICT(key) DO UPDATE SET value=excluded.value`,
		schemaVersion,
	); err != nil {
		tx.Rollback()
		return fmt.Errorf("ledger: set schema version: %w", err)
	}
	return tx.Commit()
}

func randomID(prefix string) (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(raw), nil
}

func hashPayload(payload string) string {
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}

func utcNow() time.Time {
	return time.Now().UTC()
}

func appendEventTx(tx *sql.Tx, event Event) error {
	if event.CreatedAt.IsZero() {
		event.CreatedAt = utcNow()
	}
	_, err := tx.Exec(
		`INSERT INTO ledger_events(delivery_id,compita_id,attempt_id,event_type,payload,generation,created_at)
		 VALUES(?,?,?,?,?,?,?)`,
		event.DeliveryID, event.CompitaID, event.AttemptID, event.Type, event.Payload,
		event.Generation, event.CreatedAt.Format(time.RFC3339Nano),
	)
	return err
}

func (l *Ledger) appendEvent(event Event) error {
	tx, err := l.db.Begin()
	if err != nil {
		return err
	}
	if err := appendEventTx(tx, event); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (l *Ledger) SaveObjective(compitaID string, objectiveJSON []byte) error {
	if compitaID == "" || len(objectiveJSON) == 0 {
		return errors.New("ledger: objective projection is empty")
	}
	now := utcNow().Format(time.RFC3339Nano)
	_, err := l.db.Exec(
		`INSERT INTO objectives(compita_id,objective_json,migrated_from,updated_at)
		 VALUES(?,?,NULL,?)
		 ON CONFLICT(compita_id) DO UPDATE SET
		   objective_json=excluded.objective_json,
		   updated_at=excluded.updated_at`,
		compitaID, string(objectiveJSON), now,
	)
	if err != nil {
		return fmt.Errorf("ledger: save objective: %w", err)
	}
	return nil
}

func (l *Ledger) LoadObjective(compitaID string) ([]byte, bool, error) {
	var raw string
	err := l.db.QueryRow(
		`SELECT objective_json FROM objectives WHERE compita_id=?`,
		compitaID,
	).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("ledger: load objective: %w", err)
	}
	return []byte(raw), true, nil
}

func (l *Ledger) Remember(scope, fact, provenance string) (MemoryFact, error) {
	scope = strings.TrimSpace(scope)
	fact = strings.TrimSpace(fact)
	provenance = strings.TrimSpace(provenance)
	if scope == "" || fact == "" {
		return MemoryFact{}, errors.New("ledger: memory scope and fact are required")
	}
	now := utcNow()
	res, err := l.db.Exec(
		`INSERT INTO memories(scope,fact,provenance,created_at) VALUES(?,?,?,?)`,
		scope, fact, provenance, now.Format(time.RFC3339Nano),
	)
	if err != nil {
		return MemoryFact{}, err
	}
	id, _ := res.LastInsertId()
	return MemoryFact{ID: id, Scope: scope, Fact: fact, Provenance: provenance, CreatedAt: now}, nil
}

// ErrMemoryNotFound means no fact with that ID is stored in the scope.
var ErrMemoryNotFound = errors.New("ledger: no such memory")

func (l *Ledger) ForgetMemory(scope string, memoryID int64) error {
	scope = strings.TrimSpace(scope)
	res, err := l.db.Exec(`DELETE FROM memories WHERE scope=? AND memory_id=?`, scope, memoryID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrMemoryNotFound
	}
	return nil
}

func (l *Ledger) ForgetAllMemories(scope string) error {
	scope = strings.TrimSpace(scope)
	_, err := l.db.Exec(`DELETE FROM memories WHERE scope=?`, scope)
	return err
}

func (l *Ledger) ListMemories(scope string) ([]MemoryFact, error) {
	rows, err := l.db.Query(
		`SELECT memory_id,scope,fact,provenance,created_at
		   FROM memories
		  WHERE scope=? OR scope='shared'
		  ORDER BY memory_id`,
		strings.TrimSpace(scope),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	memories := make([]MemoryFact, 0)
	for rows.Next() {
		var m MemoryFact
		var created string
		if err := rows.Scan(&m.ID, &m.Scope, &m.Fact, &m.Provenance, &created); err != nil {
			return nil, err
		}
		m.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		memories = append(memories, m)
	}
	return memories, nil
}

func parseRoomMemberList(raw string) []string {
	members := []string{}
	if err := json.Unmarshal([]byte(raw), &members); err != nil {
		return []string{}
	}
	return members
}

func normalizeRoomMembers(lead string, members []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, member := range append([]string{lead}, members...) {
		member = strings.TrimSpace(member)
		if member == "" || seen[member] {
			continue
		}
		seen[member] = true
		out = append(out, member)
	}
	return out
}

func (l *Ledger) CreateRoom(name, lead string, members []string) (Room, error) {
	name = strings.TrimSpace(name)
	lead = strings.TrimSpace(lead)
	if name == "" || lead == "" {
		return Room{}, ErrRoomNotFound
	}
	memberList := normalizeRoomMembers(lead, members)
	if len(memberList) == 0 {
		return Room{}, ErrRoomNotFound
	}
	roomID, err := randomID("room:")
	if err != nil {
		return Room{}, err
	}
	membersJSON, err := json.Marshal(memberList)
	if err != nil {
		return Room{}, err
	}
	now := utcNow()
	_, err = l.db.Exec(
		`INSERT INTO rooms(room_id,name,lead_compita_id,status,members_json,created_at,updated_at)
		 VALUES(?,?,?,?,?,?,?)`,
		roomID, name, lead, "active", string(membersJSON),
		now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano),
	)
	if err != nil {
		return Room{}, err
	}
	return Room{
		RoomID: roomID, Name: name, LeadCompitaID: lead, Status: "active",
		Members: memberList, CreatedAt: now, UpdatedAt: now,
	}, nil
}

func scanRoom(row interface {
	Scan(...any) error
}) (Room, error) {
	var room Room
	var members, created, updated string
	err := row.Scan(&room.RoomID, &room.Name, &room.LeadCompitaID, &room.Status, &members, &created, &updated)
	if err != nil {
		return Room{}, err
	}
	room.Members = parseRoomMemberList(members)
	room.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	room.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return room, nil
}

func (l *Ledger) GetRoom(roomID string) (Room, error) {
	room, err := scanRoom(l.db.QueryRow(
		`SELECT room_id,name,lead_compita_id,status,members_json,created_at,updated_at
		   FROM rooms WHERE room_id=?`,
		strings.TrimSpace(roomID),
	))
	if errors.Is(err, sql.ErrNoRows) {
		return Room{}, ErrRoomNotFound
	}
	if err != nil {
		return Room{}, err
	}
	return room, nil
}

func (l *Ledger) ListRooms(status string) ([]Room, error) {
	status = strings.TrimSpace(status)
	var (
		rows *sql.Rows
		err  error
	)
	if status == "" {
		rows, err = l.db.Query(
			`SELECT room_id,name,lead_compita_id,status,members_json,created_at,updated_at
			   FROM rooms ORDER BY created_at DESC`,
		)
	} else {
		rows, err = l.db.Query(
			`SELECT room_id,name,lead_compita_id,status,members_json,created_at,updated_at
			   FROM rooms WHERE status=? ORDER BY created_at DESC`,
			status,
		)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rooms := []Room{}
	for rows.Next() {
		room, err := scanRoom(rows)
		if err != nil {
			return nil, err
		}
		rooms = append(rooms, room)
	}
	return rooms, nil
}

func (l *Ledger) ReassignRoomLead(roomID, lead string) error {
	room, err := l.GetRoom(roomID)
	if err != nil {
		return err
	}
	lead = strings.TrimSpace(lead)
	if lead == "" {
		return ErrRoomNotFound
	}
	isMember := false
	for _, member := range room.Members {
		if member == lead {
			isMember = true
			break
		}
	}
	if !isMember {
		return ErrRoomNotFound
	}
	_, err = l.db.Exec(
		`UPDATE rooms SET lead_compita_id=?,updated_at=? WHERE room_id=?`,
		lead, utcNow().Format(time.RFC3339Nano), roomID,
	)
	return err
}

func (l *Ledger) setRoomStatus(roomID, status string) error {
	res, err := l.db.Exec(
		`UPDATE rooms SET status=?,updated_at=? WHERE room_id=?`,
		status, utcNow().Format(time.RFC3339Nano), strings.TrimSpace(roomID),
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrRoomNotFound
	}
	return nil
}

func (l *Ledger) ArchiveRoom(roomID string) error { return l.setRoomStatus(roomID, "archived") }
func (l *Ledger) RestoreRoom(roomID string) error { return l.setRoomStatus(roomID, "active") }

func (l *Ledger) HandoffRoom(roomID, from, to, artifactPath string, revision int) (RoomHandoff, error) {
	// One transaction covers the cycle/hop check and the insert so concurrent
	// handoffs cannot both pass the check.
	tx, err := l.db.Begin()
	if err != nil {
		return RoomHandoff{}, err
	}
	defer tx.Rollback()
	room, err := scanRoom(tx.QueryRow(
		`SELECT room_id,name,lead_compita_id,status,members_json,created_at,updated_at
		   FROM rooms WHERE room_id=?`,
		strings.TrimSpace(roomID),
	))
	if errors.Is(err, sql.ErrNoRows) {
		return RoomHandoff{}, ErrRoomNotFound
	}
	if err != nil {
		return RoomHandoff{}, err
	}
	if room.Status != "active" {
		return RoomHandoff{}, ErrRoomNotFound
	}
	from = strings.TrimSpace(from)
	to = strings.TrimSpace(to)
	artifactPath = strings.TrimSpace(artifactPath)
	if artifactPath == "" || revision < 1 {
		return RoomHandoff{}, ErrRoomCycle
	}
	member := func(id string) bool {
		for _, memberID := range room.Members {
			if memberID == id {
				return true
			}
		}
		return false
	}
	if !member(from) || !member(to) {
		return RoomHandoff{}, ErrRoomNotFound
	}

	rows, err := tx.Query(
		`SELECT from_compita_id,to_compita_id FROM room_handoffs
		  WHERE room_id=?`,
		room.RoomID,
	)
	if err != nil {
		return RoomHandoff{}, err
	}
	seen := map[string]bool{}
	count := 0
	for rows.Next() {
		var a, b string
		if err := rows.Scan(&a, &b); err != nil {
			rows.Close()
			return RoomHandoff{}, err
		}
		seen[a] = true
		seen[b] = true
		count++
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return RoomHandoff{}, err
	}
	rows.Close()
	if from == to || seen[to] {
		return RoomHandoff{}, ErrRoomCycle
	}
	if count+1 > 8 {
		return RoomHandoff{}, ErrRoomHopLimit
	}

	handoffID, err := randomID("handoff:")
	if err != nil {
		return RoomHandoff{}, err
	}
	pathJSON, _ := json.Marshal(append([]string{from}, to))
	now := utcNow()
	hops := count + 1
	_, err = tx.Exec(
		`INSERT INTO room_handoffs(handoff_id,room_id,from_compita_id,to_compita_id,artifact_path,revision,hops,path_json,created_at)
		 VALUES(?,?,?,?,?,?,?,?,?)`,
		handoffID, room.RoomID, from, to, artifactPath, revision, hops, string(pathJSON),
		now.Format(time.RFC3339Nano),
	)
	if err != nil {
		return RoomHandoff{}, err
	}
	if err := appendEventTx(tx, Event{
		CompitaID: to, Type: "room_handoff",
		Payload: artifactPath, Generation: revision,
	}); err != nil {
		return RoomHandoff{}, err
	}
	if err := tx.Commit(); err != nil {
		return RoomHandoff{}, err
	}
	return RoomHandoff{
		HandoffID: handoffID, RoomID: room.RoomID, FromCompitaID: from,
		ToCompitaID: to, ArtifactPath: artifactPath, Revision: revision,
		Hops: hops, CreatedAt: now,
	}, nil
}

func (l *Ledger) ListRoomHandoffs(roomID string) ([]RoomHandoff, error) {
	rows, err := l.db.Query(
		`SELECT handoff_id,room_id,from_compita_id,to_compita_id,artifact_path,revision,hops,created_at
		   FROM room_handoffs WHERE room_id=? ORDER BY created_at ASC`,
		strings.TrimSpace(roomID),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	handoffs := []RoomHandoff{}
	for rows.Next() {
		var handoff RoomHandoff
		var created string
		if err := rows.Scan(
			&handoff.HandoffID, &handoff.RoomID, &handoff.FromCompitaID,
			&handoff.ToCompitaID, &handoff.ArtifactPath, &handoff.Revision,
			&handoff.Hops, &created,
		); err != nil {
			return nil, err
		}
		handoff.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		handoffs = append(handoffs, handoff)
	}
	return handoffs, nil
}

func validatePlaybookSteps(steps []PlaybookStep) error {
	if len(steps) < 1 || len(steps) > 8 {
		return ErrInvalidPlaybook
	}
	for _, step := range steps {
		step.Type = strings.TrimSpace(step.Type)
		switch step.Type {
		case "compita", "reviewer":
			if strings.TrimSpace(step.CompitaID) == "" || strings.TrimSpace(step.Prompt) == "" {
				return ErrInvalidPlaybook
			}
		case "approval":
			if strings.TrimSpace(step.Prompt) == "" {
				return ErrInvalidPlaybook
			}
		case "artifact":
			if strings.TrimSpace(step.Artifact) == "" {
				return ErrInvalidPlaybook
			}
		default:
			return ErrInvalidPlaybook
		}
	}
	return nil
}

func (l *Ledger) CreatePlaybook(name string, steps []PlaybookStep) (Playbook, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Playbook{}, ErrInvalidPlaybook
	}
	if err := validatePlaybookSteps(steps); err != nil {
		return Playbook{}, err
	}
	stepsJSON, err := json.Marshal(steps)
	if err != nil {
		return Playbook{}, err
	}
	playbookID, err := randomID("playbook:")
	if err != nil {
		return Playbook{}, err
	}
	now := utcNow()
	_, err = l.db.Exec(
		`INSERT INTO playbooks(playbook_id,name,version,steps_json,status,created_at,updated_at)
		 VALUES(?,?,?,?,?,?,?)`,
		playbookID, name, 1, string(stepsJSON), "active",
		now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano),
	)
	if err != nil {
		return Playbook{}, err
	}
	return Playbook{
		PlaybookID: playbookID, Name: name, Version: 1, Steps: steps,
		Status: "active", CreatedAt: now, UpdatedAt: now,
	}, nil
}

func scanPlaybook(row interface{ Scan(...any) error }) (Playbook, error) {
	var playbook Playbook
	var steps, created, updated string
	err := row.Scan(
		&playbook.PlaybookID, &playbook.Name, &playbook.Version,
		&steps, &playbook.Status, &created, &updated,
	)
	if err != nil {
		return Playbook{}, err
	}
	if err := json.Unmarshal([]byte(steps), &playbook.Steps); err != nil {
		return Playbook{}, err
	}
	playbook.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	playbook.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return playbook, nil
}

func (l *Ledger) GetPlaybook(playbookID string) (Playbook, error) {
	playbook, err := scanPlaybook(l.db.QueryRow(
		`SELECT playbook_id,name,version,steps_json,status,created_at,updated_at
		   FROM playbooks WHERE playbook_id=?`,
		strings.TrimSpace(playbookID),
	))
	if errors.Is(err, sql.ErrNoRows) {
		return Playbook{}, ErrPlaybookNotFound
	}
	if err != nil {
		return Playbook{}, err
	}
	return playbook, nil
}

func (l *Ledger) ListPlaybooks(status string) ([]Playbook, error) {
	status = strings.TrimSpace(status)
	var (
		rows *sql.Rows
		err  error
	)
	if status == "" {
		rows, err = l.db.Query(
			`SELECT playbook_id,name,version,steps_json,status,created_at,updated_at
			   FROM playbooks ORDER BY created_at DESC`,
		)
	} else {
		rows, err = l.db.Query(
			`SELECT playbook_id,name,version,steps_json,status,created_at,updated_at
			   FROM playbooks WHERE status=? ORDER BY created_at DESC`,
			status,
		)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	playbooks := []Playbook{}
	for rows.Next() {
		playbook, err := scanPlaybook(rows)
		if err != nil {
			return nil, err
		}
		playbooks = append(playbooks, playbook)
	}
	return playbooks, nil
}

func (l *Ledger) setPlaybookStatus(playbookID, status string) error {
	res, err := l.db.Exec(
		`UPDATE playbooks SET status=?,updated_at=? WHERE playbook_id=?`,
		status, utcNow().Format(time.RFC3339Nano), strings.TrimSpace(playbookID),
	)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrPlaybookNotFound
	}
	return nil
}

func (l *Ledger) ArchivePlaybook(playbookID string) error {
	return l.setPlaybookStatus(playbookID, "archived")
}

func (l *Ledger) RestorePlaybook(playbookID string) error {
	return l.setPlaybookStatus(playbookID, "active")
}

func (l *Ledger) StartPlaybookRun(playbookID, trigger, owner string) (PlaybookRun, error) {
	playbook, err := l.GetPlaybook(playbookID)
	if err != nil {
		return PlaybookRun{}, err
	}
	if playbook.Status != "active" {
		return PlaybookRun{}, ErrPlaybookNotFound
	}
	runID, err := randomID("run:")
	if err != nil {
		return PlaybookRun{}, err
	}
	trigger = strings.TrimSpace(trigger)
	owner = strings.TrimSpace(owner)
	if trigger == "" {
		trigger = "manual"
	}
	now := utcNow()
	_, err = l.db.Exec(
		`INSERT INTO playbook_runs(run_id,playbook_id,playbook_version,trigger,owner,status,current_step,artifact_output,created_at,updated_at)
		 VALUES(?,?,?,?,?,?,?,?,?,?)`,
		runID, playbook.PlaybookID, playbook.Version, trigger, owner,
		"running", 0, "", now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano),
	)
	if err != nil {
		return PlaybookRun{}, err
	}
	return PlaybookRun{
		RunID: runID, PlaybookID: playbook.PlaybookID,
		PlaybookVersion: playbook.Version, Trigger: trigger, Owner: owner,
		Status: "running", CurrentStep: 0, CreatedAt: now, UpdatedAt: now,
	}, nil
}

func scanPlaybookRun(row interface{ Scan(...any) error }) (PlaybookRun, error) {
	var run PlaybookRun
	var artifact, created, updated string
	err := row.Scan(
		&run.RunID, &run.PlaybookID, &run.PlaybookVersion, &run.Trigger,
		&run.Owner, &run.Status, &run.CurrentStep, &artifact, &created, &updated,
	)
	if err != nil {
		return PlaybookRun{}, err
	}
	run.ArtifactOutput = artifact
	run.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	run.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return run, nil
}

func (l *Ledger) GetPlaybookRun(runID string) (PlaybookRun, error) {
	run, err := scanPlaybookRun(l.db.QueryRow(
		`SELECT run_id,playbook_id,playbook_version,trigger,owner,status,current_step,
		        COALESCE(artifact_output,''),created_at,updated_at
		   FROM playbook_runs WHERE run_id=?`,
		strings.TrimSpace(runID),
	))
	if errors.Is(err, sql.ErrNoRows) {
		return PlaybookRun{}, ErrPlaybookRunNotFound
	}
	if err != nil {
		return PlaybookRun{}, err
	}
	return run, nil
}

func (l *Ledger) AdvancePlaybookRun(runID, state string) (PlaybookRun, error) {
	run, err := l.GetPlaybookRun(runID)
	if err != nil {
		return PlaybookRun{}, err
	}
	if run.Status != "running" {
		return run, nil
	}
	playbook, err := l.GetPlaybook(run.PlaybookID)
	if err != nil {
		return PlaybookRun{}, err
	}
	nextStep := run.CurrentStep + 1
	status := "running"
	artifactOutput := run.ArtifactOutput
	state = strings.TrimSpace(state)
	if run.CurrentStep < len(playbook.Steps) && playbook.Steps[run.CurrentStep].Type == "approval" && state != "approved" {
		return run, ErrApprovalRequired
	}
	if strings.HasPrefix(state, "artifact:") {
		artifactOutput = strings.TrimSpace(strings.TrimPrefix(state, "artifact:"))
	}
	if nextStep >= len(playbook.Steps) {
		nextStep = len(playbook.Steps)
		status = "completed"
	}
	now := utcNow()
	_, err = l.db.Exec(
		`UPDATE playbook_runs SET status=?,current_step=?,artifact_output=?,updated_at=? WHERE run_id=?`,
		status, nextStep, artifactOutput, now.Format(time.RFC3339Nano), run.RunID,
	)
	if err != nil {
		return PlaybookRun{}, err
	}
	run.Status = status
	run.CurrentStep = nextStep
	run.ArtifactOutput = artifactOutput
	run.UpdatedAt = now
	return run, nil
}

func (l *Ledger) CreateRoutine(name, skillName string, skillVersion int, trigger string) (Routine, error) {
	name = strings.TrimSpace(name)
	skillName = strings.TrimSpace(skillName)
	trigger = strings.TrimSpace(trigger)
	if name == "" || skillName == "" {
		return Routine{}, ErrRoutineNotFound
	}
	if skillVersion < 1 {
		skillVersion = 1
	}
	if trigger == "" {
		trigger = "manual"
	}
	routineID, err := randomID("routine:")
	if err != nil {
		return Routine{}, err
	}
	now := utcNow()
	_, err = l.db.Exec(
		`INSERT INTO routines(routine_id,name,skill_name,skill_version,enabled,trigger,created_at,updated_at)
		 VALUES(?,?,?,?,?,?,?,?)`,
		routineID, name, skillName, skillVersion, 0, trigger,
		now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano),
	)
	if err != nil {
		return Routine{}, err
	}
	return Routine{
		RoutineID: routineID, Name: name, SkillName: skillName,
		SkillVersion: skillVersion, Enabled: false, Trigger: trigger,
		CreatedAt: now, UpdatedAt: now,
	}, nil
}

func scanRoutine(row interface{ Scan(...any) error }) (Routine, error) {
	var routine Routine
	var enabled int
	var created, updated string
	err := row.Scan(
		&routine.RoutineID, &routine.Name, &routine.SkillName,
		&routine.SkillVersion, &enabled, &routine.Trigger, &created, &updated,
	)
	if err != nil {
		return Routine{}, err
	}
	routine.Enabled = enabled != 0
	routine.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	routine.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return routine, nil
}

func (l *Ledger) ListRoutines() ([]Routine, error) {
	rows, err := l.db.Query(
		`SELECT routine_id,name,skill_name,skill_version,enabled,trigger,created_at,updated_at
		   FROM routines ORDER BY created_at DESC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	routines := []Routine{}
	for rows.Next() {
		routine, err := scanRoutine(rows)
		if err != nil {
			return nil, err
		}
		routines = append(routines, routine)
	}
	return routines, nil
}

func (l *Ledger) SetRoutineEnabled(routineID string, enabled bool) (Routine, error) {
	res, err := l.db.Exec(
		`UPDATE routines SET enabled=?,updated_at=? WHERE routine_id=?`,
		map[bool]int{false: 0, true: 1}[enabled],
		utcNow().Format(time.RFC3339Nano),
		strings.TrimSpace(routineID),
	)
	if err != nil {
		return Routine{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Routine{}, ErrRoutineNotFound
	}
	routine, err := scanRoutine(l.db.QueryRow(
		`SELECT routine_id,name,skill_name,skill_version,enabled,trigger,created_at,updated_at
		   FROM routines WHERE routine_id=?`,
		strings.TrimSpace(routineID),
	))
	if err != nil {
		return Routine{}, err
	}
	return routine, nil
}

func (l *Ledger) UpsertConnector(compitaID, kind string, readOnly bool, configJSON string) (Connector, error) {
	compitaID = strings.TrimSpace(compitaID)
	kind = strings.TrimSpace(kind)
	if compitaID == "" || kind == "" {
		return Connector{}, ErrConnectorNotFound
	}
	now := utcNow()
	connectorID, err := randomID("connector:")
	if err != nil {
		return Connector{}, err
	}
	readOnlyInt := 0
	if readOnly {
		readOnlyInt = 1
	}
	_, err = l.db.Exec(
		`INSERT INTO connectors(connector_id,compita_id,kind,read_only,status,config_json,created_at,updated_at)
		 VALUES(?,?,?,?,?,?,?,?)
		 ON CONFLICT(compita_id,kind) DO UPDATE SET
		   read_only=excluded.read_only,
		   status='configured',
		   config_json=excluded.config_json,
		   updated_at=excluded.updated_at`,
		connectorID, compitaID, kind, readOnlyInt, "configured", configJSON,
		now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano),
	)
	if err != nil {
		return Connector{}, err
	}
	return l.GetConnector(compitaID, kind)
}

func scanConnector(row interface{ Scan(...any) error }) (Connector, error) {
	var connector Connector
	var readOnly int
	var created, updated string
	err := row.Scan(
		&connector.ConnectorID, &connector.CompitaID, &connector.Kind,
		&readOnly, &connector.Status, &connector.ConfigJSON, &created, &updated,
	)
	if err != nil {
		return Connector{}, err
	}
	connector.ReadOnly = readOnly != 0
	connector.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	connector.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return connector, nil
}

func (l *Ledger) GetConnector(compitaID, kind string) (Connector, error) {
	connector, err := scanConnector(l.db.QueryRow(
		`SELECT connector_id,compita_id,kind,read_only,status,config_json,created_at,updated_at
		   FROM connectors WHERE compita_id=? AND kind=?`,
		strings.TrimSpace(compitaID), strings.TrimSpace(kind),
	))
	if errors.Is(err, sql.ErrNoRows) {
		return Connector{}, ErrConnectorNotFound
	}
	if err != nil {
		return Connector{}, err
	}
	return connector, nil
}

func (l *Ledger) ListConnectors(compitaID string) ([]Connector, error) {
	compitaID = strings.TrimSpace(compitaID)
	var (
		rows *sql.Rows
		err  error
	)
	if compitaID == "" {
		rows, err = l.db.Query(
			`SELECT connector_id,compita_id,kind,read_only,status,config_json,created_at,updated_at
			   FROM connectors ORDER BY created_at DESC`,
		)
	} else {
		rows, err = l.db.Query(
			`SELECT connector_id,compita_id,kind,read_only,status,config_json,created_at,updated_at
			   FROM connectors WHERE compita_id=? ORDER BY created_at DESC`,
			compitaID,
		)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	connectors := []Connector{}
	for rows.Next() {
		connector, err := scanConnector(rows)
		if err != nil {
			return nil, err
		}
		connectors = append(connectors, connector)
	}
	return connectors, nil
}

func (l *Ledger) RecordArtifact(compitaID, path, digest string, size int64, preview string) (Artifact, error) {
	tx, err := l.db.Begin()
	if err != nil {
		return Artifact{}, err
	}
	var oldDigest string
	var revision int
	err = tx.QueryRow(
		`SELECT digest,revision FROM artifacts
		  WHERE compita_id=? AND path=?
		  ORDER BY revision DESC LIMIT 1`,
		compitaID, path,
	).Scan(&oldDigest, &revision)
	if err == nil && oldDigest == digest {
		tx.Rollback()
		return l.GetArtifactLatest(compitaID, path)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		tx.Rollback()
		return Artifact{}, err
	}
	revision++
	receiptID, err := randomID("artifact:")
	if err != nil {
		tx.Rollback()
		return Artifact{}, err
	}
	now := utcNow()
	if _, err := tx.Exec(
		`INSERT INTO artifacts(receipt_id,compita_id,path,digest,size,revision,preview,created_at)
		 VALUES(?,?,?,?,?,?,?,?)`,
		receiptID, compitaID, path, digest, size, revision, preview, now.Format(time.RFC3339Nano),
	); err != nil {
		tx.Rollback()
		return Artifact{}, err
	}
	if err := appendEventTx(tx, Event{
		CompitaID: compitaID, Type: "artifact_recorded",
		Payload: path, Generation: revision,
	}); err != nil {
		tx.Rollback()
		return Artifact{}, err
	}
	if err := tx.Commit(); err != nil {
		return Artifact{}, err
	}
	return Artifact{
		ReceiptID: receiptID, CompitaID: compitaID, Path: path, Digest: digest,
		Size: size, Revision: revision, Preview: preview, CreatedAt: now,
	}, nil
}

func (l *Ledger) GetArtifactLatest(compitaID, path string) (Artifact, error) {
	var a Artifact
	var created string
	err := l.db.QueryRow(
		`SELECT receipt_id,compita_id,path,digest,size,revision,COALESCE(preview,''),created_at
		   FROM artifacts
		  WHERE compita_id=? AND path=?
		  ORDER BY revision DESC LIMIT 1`,
		compitaID, path,
	).Scan(
		&a.ReceiptID, &a.CompitaID, &a.Path, &a.Digest, &a.Size,
		&a.Revision, &a.Preview, &created,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Artifact{}, ErrNoDelivery
	}
	if err != nil {
		return Artifact{}, err
	}
	a.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	return a, nil
}

func (l *Ledger) GetArtifact(receiptID string) (Artifact, error) {
	var a Artifact
	var created string
	err := l.db.QueryRow(
		`SELECT receipt_id,compita_id,path,digest,size,revision,COALESCE(preview,''),created_at
		   FROM artifacts WHERE receipt_id=?`,
		receiptID,
	).Scan(
		&a.ReceiptID, &a.CompitaID, &a.Path, &a.Digest, &a.Size,
		&a.Revision, &a.Preview, &created,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Artifact{}, ErrNoDelivery
	}
	if err != nil {
		return Artifact{}, err
	}
	a.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	return a, nil
}

func (l *Ledger) ListArtifacts(compitaID string) ([]Artifact, error) {
	rows, err := l.db.Query(
		`SELECT receipt_id,compita_id,path,digest,size,revision,COALESCE(preview,''),created_at
		   FROM artifacts
		  WHERE compita_id=?
		  ORDER BY path,revision DESC`,
		compitaID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	artifacts := make([]Artifact, 0)
	for rows.Next() {
		var a Artifact
		var created string
		if err := rows.Scan(
			&a.ReceiptID, &a.CompitaID, &a.Path, &a.Digest, &a.Size,
			&a.Revision, &a.Preview, &created,
		); err != nil {
			return nil, err
		}
		a.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		artifacts = append(artifacts, a)
	}
	return artifacts, nil
}

func (l *Ledger) RecordRemoteReceipt(computeID, jobID string, generation int, result, errorText string) (RemoteReceipt, error) {
	receiptID, err := randomID("remote:")
	if err != nil {
		return RemoteReceipt{}, err
	}
	now := utcNow()
	_, err = l.db.Exec(
		`INSERT INTO remote_receipts(receipt_id,compute_id,job_id,generation,result,error,state,created_at,updated_at)
		 VALUES(?,?,?,?,?,?,?,?,?)
		 ON CONFLICT(compute_id,job_id) DO UPDATE SET
		   generation=CASE WHEN excluded.generation>remote_receipts.generation
		                    THEN excluded.generation ELSE remote_receipts.generation END,
		   result=CASE WHEN excluded.generation>remote_receipts.generation
		                THEN excluded.result ELSE remote_receipts.result END,
		   error=CASE WHEN excluded.generation>remote_receipts.generation
		                THEN excluded.error ELSE remote_receipts.error END,
		   state=CASE WHEN excluded.generation>remote_receipts.generation
		                THEN 'received' ELSE remote_receipts.state END,
		   updated_at=excluded.updated_at`,
		receiptID, computeID, jobID, generation, result, errorText, "received",
		now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano),
	)
	if err != nil {
		return RemoteReceipt{}, err
	}
	var rr RemoteReceipt
	var created, updated string
	err = l.db.QueryRow(
		`SELECT receipt_id,compute_id,job_id,generation,result,error,state,created_at,updated_at
		   FROM remote_receipts WHERE compute_id=? AND job_id=?`,
		computeID, jobID,
	).Scan(
		&rr.ReceiptID, &rr.ComputeID, &rr.JobID, &rr.Generation,
		&rr.Result, &rr.Error, &rr.State, &created, &updated,
	)
	if err != nil {
		return RemoteReceipt{}, err
	}
	rr.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	rr.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return rr, nil
}

func (l *Ledger) MarkRemoteSettled(computeID, jobID string) error {
	_, err := l.db.Exec(
		`UPDATE remote_receipts SET state='settled',updated_at=? WHERE compute_id=? AND job_id=?`,
		utcNow().Format(time.RFC3339Nano), computeID, jobID,
	)
	return err
}

func (l *Ledger) MarkRemoteUnconfirmed(computeID, jobID string) error {
	_, err := l.db.Exec(
		`UPDATE remote_receipts SET state='unconfirmed',updated_at=? WHERE compute_id=? AND job_id=?`,
		utcNow().Format(time.RFC3339Nano), computeID, jobID,
	)
	return err
}

func (l *Ledger) RecordApprovalReceipt(compitaID, origin, tool, decision, execution, reason string) (ApprovalReceipt, error) {
	receiptID, err := randomID("approval:")
	if err != nil {
		return ApprovalReceipt{}, err
	}
	now := utcNow()
	_, err = l.db.Exec(
		`INSERT INTO approval_receipts(receipt_id,compita_id,origin,tool,decision,execution,reason,created_at)
		 VALUES(?,?,?,?,?,?,?,?)`,
		receiptID, compitaID, origin, tool, decision, execution, reason,
		now.Format(time.RFC3339Nano),
	)
	if err != nil {
		return ApprovalReceipt{}, err
	}
	return ApprovalReceipt{
		ReceiptID: receiptID, CompitaID: compitaID, Origin: origin, Tool: tool,
		Decision: decision, Execution: execution, Reason: reason, CreatedAt: now,
	}, nil
}

func (l *Ledger) ListApprovalReceipts(compitaID string) ([]ApprovalReceipt, error) {
	rows, err := l.db.Query(
		`SELECT receipt_id,COALESCE(compita_id,''),origin,tool,decision,execution,COALESCE(reason,''),created_at
		   FROM approval_receipts
		  WHERE (?='' OR compita_id=?)
		  ORDER BY created_at,receipt_id`,
		compitaID, compitaID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ApprovalReceipt, 0)
	for rows.Next() {
		var r ApprovalReceipt
		var created string
		if err := rows.Scan(
			&r.ReceiptID, &r.CompitaID, &r.Origin, &r.Tool,
			&r.Decision, &r.Execution, &r.Reason, &created,
		); err != nil {
			return nil, err
		}
		r.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		out = append(out, r)
	}
	return out, nil
}

func (l *Ledger) Enqueue(compitaID, idempotencyKey, payload string) (Delivery, error) {
	if compitaID == "" || idempotencyKey == "" {
		return Delivery{}, errors.New("ledger: delivery identity is required")
	}
	hash := hashPayload(payload)
	tx, err := l.db.Begin()
	if err != nil {
		return Delivery{}, err
	}
	var existing Delivery
	var leaseUntil string
	var created, updated string
	err = tx.QueryRow(
		`SELECT delivery_id,compita_id,payload,payload_hash,idempotency_key,revision,generation,
		        state,COALESCE(attempt_id,''),COALESCE(lease_id,''),COALESCE(lease_until,''),
		        created_at,updated_at
		   FROM deliveries
		  WHERE compita_id=? AND idempotency_key=?`,
		compitaID, idempotencyKey,
	).Scan(
		&existing.DeliveryID, &existing.CompitaID, &existing.Payload, &existing.PayloadHash,
		&existing.IdempotencyKey, &existing.Revision, &existing.Generation, &existing.State,
		&existing.AttemptID, &existing.LeaseID, &leaseUntil, &created, &updated,
	)
	if err == nil {
		if existing.PayloadHash != hash || existing.Payload != payload {
			tx.Rollback()
			return Delivery{}, ErrConflict
		}
		tx.Rollback()
		if leaseUntil != "" {
			existing.LeaseUntil, _ = time.Parse(time.RFC3339Nano, leaseUntil)
		}
		existing.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		existing.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
		return existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		tx.Rollback()
		return Delivery{}, err
	}
	deliveryID, err := randomID("delivery:")
	if err != nil {
		tx.Rollback()
		return Delivery{}, err
	}
	now := utcNow()
	_, err = tx.Exec(
		`INSERT INTO deliveries(delivery_id,compita_id,payload,payload_hash,idempotency_key,
		                         revision,generation,state,attempt_id,lease_id,lease_until,created_at,updated_at)
		 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		deliveryID, compitaID, payload, hash, idempotencyKey, 1, 0, "queued",
		"", "", "", now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano),
	)
	if err != nil {
		tx.Rollback()
		return Delivery{}, err
	}
	if err := appendEventTx(tx, Event{
		DeliveryID: deliveryID, CompitaID: compitaID, Type: "enqueued",
		Payload: payload, Generation: 0,
	}); err != nil {
		tx.Rollback()
		return Delivery{}, err
	}
	if err := tx.Commit(); err != nil {
		return Delivery{}, err
	}
	return Delivery{
		DeliveryID: deliveryID, CompitaID: compitaID, Payload: payload, PayloadHash: hash,
		IdempotencyKey: idempotencyKey, Revision: 1, Generation: 0, State: "queued",
		CreatedAt: now, UpdatedAt: now,
	}, nil
}

func (l *Ledger) Claim(compitaID string, leaseFor time.Duration) (Delivery, error) {
	if leaseFor <= 0 {
		leaseFor = 30 * time.Second
	}
	tx, err := l.db.Begin()
	if err != nil {
		return Delivery{}, err
	}
	var paused string
	err = tx.QueryRow(
		`SELECT state FROM compita_pauses WHERE compita_id=?`,
		compitaID,
	).Scan(&paused)
	if err == nil && paused == "paused" {
		tx.Rollback()
		return Delivery{}, ErrPaused
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		tx.Rollback()
		return Delivery{}, err
	}
	var active int
	if err := tx.QueryRow(
		`SELECT COUNT(*) FROM deliveries
		  WHERE compita_id=? AND state IN ('claimed','running','completion_claimed','process_settled','verified')`,
		compitaID,
	).Scan(&active); err != nil {
		tx.Rollback()
		return Delivery{}, err
	}
	if active > 0 {
		tx.Rollback()
		return Delivery{}, ErrActiveTurn
	}
	var d Delivery
	var leaseUntil, created, updated string
	err = tx.QueryRow(
		`SELECT delivery_id,compita_id,payload,payload_hash,idempotency_key,revision,generation,
		        state,COALESCE(attempt_id,''),COALESCE(lease_id,''),COALESCE(lease_until,''),
		        created_at,updated_at
		   FROM deliveries
		  WHERE compita_id=? AND state='queued'
		  ORDER BY rowid
		  LIMIT 1`,
		compitaID,
	).Scan(
		&d.DeliveryID, &d.CompitaID, &d.Payload, &d.PayloadHash, &d.IdempotencyKey,
		&d.Revision, &d.Generation, &d.State, &d.AttemptID, &d.LeaseID, &leaseUntil,
		&created, &updated,
	)
	if errors.Is(err, sql.ErrNoRows) {
		tx.Rollback()
		return Delivery{}, ErrNoDelivery
	}
	if err != nil {
		tx.Rollback()
		return Delivery{}, err
	}
	now := utcNow()
	generation := d.Generation + 1
	attemptID, err := randomID("attempt:")
	if err != nil {
		tx.Rollback()
		return Delivery{}, err
	}
	leaseID, err := randomID("lease:")
	if err != nil {
		tx.Rollback()
		return Delivery{}, err
	}
	leaseUntilTime := now.Add(leaseFor)
	_, err = tx.Exec(
		`UPDATE deliveries
		    SET state='claimed',generation=?,attempt_id=?,lease_id=?,
		        lease_until=?,updated_at=?
		  WHERE delivery_id=? AND state='queued'`,
		generation, attemptID, leaseID, leaseUntilTime.Format(time.RFC3339Nano),
		now.Format(time.RFC3339Nano), d.DeliveryID,
	)
	if err != nil {
		tx.Rollback()
		return Delivery{}, err
	}
	_, err = tx.Exec(
		`INSERT INTO attempts(attempt_id,delivery_id,compita_id,generation,lease_id,state,created_at,updated_at)
		 VALUES(?,?,?,?,?,?,?,?)`,
		attemptID, d.DeliveryID, compitaID, generation, leaseID, "running",
		now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano),
	)
	if err != nil {
		tx.Rollback()
		return Delivery{}, err
	}
	_, err = tx.Exec(
		`INSERT INTO leases(lease_id,delivery_id,compita_id,attempt_id,generation,lease_until,state,created_at,updated_at)
		 VALUES(?,?,?,?,?,?,?,?,?)`,
		leaseID, d.DeliveryID, compitaID, attemptID, generation,
		leaseUntilTime.Format(time.RFC3339Nano), "active",
		now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano),
	)
	if err != nil {
		tx.Rollback()
		return Delivery{}, err
	}
	if err := appendEventTx(tx, Event{
		DeliveryID: d.DeliveryID, CompitaID: compitaID, AttemptID: attemptID,
		Type: "claimed", Generation: generation,
	}); err != nil {
		tx.Rollback()
		return Delivery{}, err
	}
	if err := tx.Commit(); err != nil {
		return Delivery{}, err
	}
	d.Generation = generation
	d.State = "claimed"
	d.AttemptID = attemptID
	d.LeaseID = leaseID
	d.LeaseUntil = leaseUntilTime
	d.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	d.UpdatedAt = now
	return d, nil
}

func (l *Ledger) RenewLease(deliveryID, attemptID string, generation int, leaseFor time.Duration) error {
	if leaseFor <= 0 {
		leaseFor = 30 * time.Second
	}
	now := utcNow()
	leaseUntil := now.Add(leaseFor).Format(time.RFC3339Nano)
	tx, err := l.db.Begin()
	if err != nil {
		return err
	}
	var leaseID string
	if err := tx.QueryRow(
		`SELECT lease_id FROM deliveries WHERE delivery_id=? AND attempt_id=? AND generation=?`,
		deliveryID, attemptID, generation,
	).Scan(&leaseID); errors.Is(err, sql.ErrNoRows) {
		tx.Rollback()
		return ErrStaleGeneration
	} else if err != nil {
		tx.Rollback()
		return err
	}
	res, err := tx.Exec(
		`UPDATE leases SET lease_until=?,updated_at=? WHERE lease_id=? AND state='active'`,
		leaseUntil, now.Format(time.RFC3339Nano), leaseID,
	)
	if err != nil {
		tx.Rollback()
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		tx.Rollback()
		return ErrStaleGeneration
	}
	_, err = tx.Exec(
		`UPDATE deliveries SET lease_until=?,updated_at=? WHERE delivery_id=?`,
		leaseUntil, now.Format(time.RFC3339Nano), deliveryID,
	)
	if err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (l *Ledger) PauseCompita(compitaID string) error {
	now := utcNow().Format(time.RFC3339Nano)
	_, err := l.db.Exec(
		`INSERT INTO compita_pauses(compita_id,state,updated_at) VALUES(?,?,?)
		 ON CONFLICT(compita_id) DO UPDATE SET state='paused',updated_at=excluded.updated_at`,
		compitaID, "paused", now,
	)
	return err
}

func (l *Ledger) ResumeCompita(compitaID string) error {
	now := utcNow().Format(time.RFC3339Nano)
	_, err := l.db.Exec(
		`INSERT INTO compita_pauses(compita_id,state,updated_at) VALUES(?,?,?)
		 ON CONFLICT(compita_id) DO UPDATE SET state='running',updated_at=excluded.updated_at`,
		compitaID, "running", now,
	)
	return err
}

func (l *Ledger) IsPaused(compitaID string) (bool, error) {
	var state string
	err := l.db.QueryRow(
		`SELECT state FROM compita_pauses WHERE compita_id=?`,
		compitaID,
	).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return state == "paused", nil
}

func (l *Ledger) Edit(deliveryID string, expectedRevision int, payload string) (Delivery, error) {
	tx, err := l.db.Begin()
	if err != nil {
		return Delivery{}, err
	}
	var state string
	var revision int
	if err := tx.QueryRow(
		`SELECT state,revision FROM deliveries WHERE delivery_id=?`,
		deliveryID,
	).Scan(&state, &revision); errors.Is(err, sql.ErrNoRows) {
		tx.Rollback()
		return Delivery{}, ErrNoDelivery
	} else if err != nil {
		tx.Rollback()
		return Delivery{}, err
	}
	if state != "queued" {
		tx.Rollback()
		return Delivery{}, ErrDeliveryClaimed
	}
	if revision != expectedRevision {
		tx.Rollback()
		return Delivery{}, ErrRevision
	}
	hash := hashPayload(payload)
	now := utcNow().Format(time.RFC3339Nano)
	res, err := tx.Exec(
		`UPDATE deliveries SET payload=?,payload_hash=?,revision=revision+1,updated_at=? WHERE delivery_id=?`,
		payload, hash, now, deliveryID,
	)
	if err != nil {
		tx.Rollback()
		return Delivery{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		tx.Rollback()
		return Delivery{}, ErrNoDelivery
	}
	var compitaID string
	if err := tx.QueryRow(`SELECT compita_id FROM deliveries WHERE delivery_id=?`, deliveryID).Scan(&compitaID); err != nil {
		tx.Rollback()
		return Delivery{}, err
	}
	if err := appendEventTx(tx, Event{
		DeliveryID: deliveryID, CompitaID: compitaID, Type: "edited",
		Payload: payload, Generation: 0,
	}); err != nil {
		tx.Rollback()
		return Delivery{}, err
	}
	if err := tx.Commit(); err != nil {
		return Delivery{}, err
	}
	return l.GetDelivery(deliveryID)
}

func (l *Ledger) Cancel(deliveryID string, expectedRevision int) (Delivery, error) {
	tx, err := l.db.Begin()
	if err != nil {
		return Delivery{}, err
	}
	var state string
	var revision int
	var compitaID string
	err = tx.QueryRow(
		`SELECT state,revision,compita_id FROM deliveries WHERE delivery_id=?`,
		deliveryID,
	).Scan(&state, &revision, &compitaID)
	if errors.Is(err, sql.ErrNoRows) {
		tx.Rollback()
		return Delivery{}, ErrNoDelivery
	}
	if err != nil {
		tx.Rollback()
		return Delivery{}, err
	}
	if state != "queued" {
		tx.Rollback()
		return Delivery{}, ErrDeliveryClaimed
	}
	if revision != expectedRevision {
		tx.Rollback()
		return Delivery{}, ErrRevision
	}
	now := utcNow().Format(time.RFC3339Nano)
	if _, err := tx.Exec(
		`UPDATE deliveries SET state='canceled',updated_at=? WHERE delivery_id=?`,
		now, deliveryID,
	); err != nil {
		tx.Rollback()
		return Delivery{}, err
	}
	if err := appendEventTx(tx, Event{
		DeliveryID: deliveryID, CompitaID: compitaID, Type: "canceled",
		Generation: 0,
	}); err != nil {
		tx.Rollback()
		return Delivery{}, err
	}
	if err := tx.Commit(); err != nil {
		return Delivery{}, err
	}
	return l.GetDelivery(deliveryID)
}

func (l *Ledger) Reconcile(now time.Time) (int, error) {
	if now.IsZero() {
		now = utcNow()
	}
	rows, err := l.db.Query(
		`SELECT lease_id,delivery_id,compita_id,attempt_id,generation,lease_until
		   FROM leases
		  WHERE state='active'`,
	)
	if err != nil {
		return 0, err
	}
	type staleLease struct {
		leaseID, deliveryID, compitaID, attemptID, leaseUntil string
		generation                                            int
	}
	var stale []staleLease
	for rows.Next() {
		var s staleLease
		if err := rows.Scan(&s.leaseID, &s.deliveryID, &s.compitaID, &s.attemptID, &s.generation, &s.leaseUntil); err != nil {
			rows.Close()
			return 0, err
		}
		until, err := time.Parse(time.RFC3339Nano, s.leaseUntil)
		if err == nil && !until.After(now) {
			stale = append(stale, s)
		}
	}
	rows.Close()
	reconciled := 0
	for _, s := range stale {
		tx, err := l.db.Begin()
		if err != nil {
			return reconciled, err
		}
		updatedAt := now.Format(time.RFC3339Nano)
		if _, err := tx.Exec(
			`UPDATE leases SET state='expired',updated_at=? WHERE lease_id=? AND state='active'`,
			updatedAt, s.leaseID,
		); err != nil {
			tx.Rollback()
			return reconciled, err
		}
		if _, err := tx.Exec(
			`UPDATE attempts SET state='expired',updated_at=? WHERE attempt_id=?`,
			updatedAt, s.attemptID,
		); err != nil {
			tx.Rollback()
			return reconciled, err
		}
		res, err := tx.Exec(
			`UPDATE deliveries
			    SET state='queued',generation=generation+1,attempt_id='',lease_id='',lease_until='',updated_at=?
			  WHERE delivery_id=? AND state='claimed'`,
			updatedAt, s.deliveryID,
		)
		if err != nil {
			tx.Rollback()
			return reconciled, err
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			tx.Rollback()
			continue
		}
		if err := appendEventTx(tx, Event{
			DeliveryID: s.deliveryID, CompitaID: s.compitaID, AttemptID: s.attemptID,
			Type: "lease_reconciled", Generation: s.generation + 1,
		}); err != nil {
			tx.Rollback()
			return reconciled, err
		}
		if err := tx.Commit(); err != nil {
			return reconciled, err
		}
		reconciled++
	}
	return reconciled, nil
}

func (l *Ledger) Complete(deliveryID, attemptID string, generation int, result string) error {
	tx, err := l.db.Begin()
	if err != nil {
		return err
	}
	var current int
	var state, currentAttempt string
	err = tx.QueryRow(
		`SELECT generation,state,COALESCE(attempt_id,'') FROM deliveries WHERE delivery_id=?`,
		deliveryID,
	).Scan(&current, &state, &currentAttempt)
	if errors.Is(err, sql.ErrNoRows) {
		tx.Rollback()
		return ErrNoDelivery
	}
	if err != nil {
		tx.Rollback()
		return err
	}
	if state == "terminal" {
		tx.Rollback()
		if current != generation || currentAttempt != attemptID {
			return ErrStaleGeneration
		}
		return nil
	}
	if state != "claimed" || current != generation || currentAttempt != attemptID {
		tx.Rollback()
		return ErrStaleGeneration
	}
	now := utcNow().Format(time.RFC3339Nano)
	if _, err := tx.Exec(
		`UPDATE deliveries SET state='terminal',updated_at=? WHERE delivery_id=? AND generation=?`,
		now, deliveryID, generation,
	); err != nil {
		tx.Rollback()
		return err
	}
	if _, err := tx.Exec(
		`UPDATE attempts SET state='settled',updated_at=? WHERE attempt_id=?`,
		now, attemptID,
	); err != nil {
		tx.Rollback()
		return err
	}
	if _, err := tx.Exec(
		`UPDATE leases SET state='settled',updated_at=? WHERE attempt_id=?`,
		now, attemptID,
	); err != nil {
		tx.Rollback()
		return err
	}
	var compitaID string
	if err := tx.QueryRow(`SELECT compita_id FROM deliveries WHERE delivery_id=?`, deliveryID).Scan(&compitaID); err != nil {
		tx.Rollback()
		return err
	}
	if err := appendEventTx(tx, Event{
		DeliveryID: deliveryID, CompitaID: compitaID, AttemptID: attemptID,
		Type: "completed", Payload: result, Generation: generation,
	}); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (l *Ledger) GetDelivery(deliveryID string) (Delivery, error) {
	var d Delivery
	var leaseUntil, created, updated string
	err := l.db.QueryRow(
		`SELECT delivery_id,compita_id,payload,payload_hash,idempotency_key,revision,generation,
		        state,COALESCE(attempt_id,''),COALESCE(lease_id,''),COALESCE(lease_until,''),
		        created_at,updated_at
		   FROM deliveries WHERE delivery_id=?`,
		deliveryID,
	).Scan(
		&d.DeliveryID, &d.CompitaID, &d.Payload, &d.PayloadHash, &d.IdempotencyKey,
		&d.Revision, &d.Generation, &d.State, &d.AttemptID, &d.LeaseID, &leaseUntil,
		&created, &updated,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Delivery{}, ErrNoDelivery
	}
	if err != nil {
		return Delivery{}, err
	}
	if leaseUntil != "" {
		d.LeaseUntil, _ = time.Parse(time.RFC3339Nano, leaseUntil)
	}
	d.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	d.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return d, nil
}

func (l *Ledger) ListDeliveries(compitaID string, cursor int64, limit int) ([]Delivery, []Event, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := l.db.Query(
		`SELECT delivery_id,compita_id,payload,payload_hash,idempotency_key,revision,generation,
		        state,COALESCE(attempt_id,''),COALESCE(lease_id,''),COALESCE(lease_until,''),
		        created_at,updated_at
		   FROM deliveries
		  WHERE compita_id=?
		  ORDER BY rowid
		  LIMIT ?`,
		compitaID, limit,
	)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	deliveries := make([]Delivery, 0)
	for rows.Next() {
		var d Delivery
		var leaseUntil, created, updated string
		if err := rows.Scan(
			&d.DeliveryID, &d.CompitaID, &d.Payload, &d.PayloadHash, &d.IdempotencyKey,
			&d.Revision, &d.Generation, &d.State, &d.AttemptID, &d.LeaseID, &leaseUntil,
			&created, &updated,
		); err != nil {
			return nil, nil, err
		}
		if leaseUntil != "" {
			d.LeaseUntil, _ = time.Parse(time.RFC3339Nano, leaseUntil)
		}
		d.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		d.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
		deliveries = append(deliveries, d)
	}
	events, err := l.Events(compitaID, cursor)
	if err != nil {
		return nil, nil, err
	}
	return deliveries, events, nil
}

func (l *Ledger) Events(compitaID string, cursor int64) ([]Event, error) {
	rows, err := l.db.Query(
		`SELECT event_id,COALESCE(delivery_id,''),COALESCE(compita_id,''),COALESCE(attempt_id,''),
		        event_type,COALESCE(payload,''),generation,created_at
		   FROM ledger_events
		  WHERE (?='' OR compita_id=? OR delivery_id in (
		        SELECT delivery_id FROM deliveries WHERE compita_id=?))
		    AND event_id>?
		  ORDER BY event_id
		  LIMIT 200`,
		compitaID, compitaID, compitaID, cursor,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := make([]Event, 0)
	for rows.Next() {
		var e Event
		var created string
		if err := rows.Scan(
			&e.ID, &e.DeliveryID, &e.CompitaID, &e.AttemptID, &e.Type,
			&e.Payload, &e.Generation, &created,
		); err != nil {
			return nil, err
		}
		e.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		events = append(events, e)
	}
	return events, nil
}
