package ledger

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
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
	ErrConflict        = errors.New("ledger: idempotency key already has different payload")
	ErrNoDelivery      = errors.New("ledger: no queued delivery")
	ErrStaleGeneration = errors.New("ledger: stale generation")
	ErrDeliveryClaimed = errors.New("ledger: delivery has already been claimed")
	ErrPaused          = errors.New("ledger: Compita delivery inbox is paused")
	ErrActiveTurn      = errors.New("ledger: Compita already has an active turn")
	ErrRevision        = errors.New("ledger: delivery revision is stale")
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
