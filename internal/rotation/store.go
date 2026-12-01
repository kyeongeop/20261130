package rotation

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// schemaStatements are applied idempotently when the console opens. The
// jsonstore driver executes one statement per Exec call, like many simple
// drivers.
var schemaStatements = []string{`
CREATE TABLE IF NOT EXISTS rotations (
	id              VARCHAR(64) PRIMARY KEY,
	status          VARCHAR(32) NOT NULL,
	current_stage   VARCHAR(64) NOT NULL,
	previous_stage  VARCHAR(64),
	old_version     INTEGER NOT NULL,
	new_version     INTEGER NOT NULL,
	rollback_stage  VARCHAR(64),
	created_at      VARCHAR(40) NOT NULL,
	updated_at      VARCHAR(40) NOT NULL
	)
`, `
CREATE TABLE IF NOT EXISTS rotation_events (
	id          INTEGER PRIMARY KEY,
	rotation_id VARCHAR(64) NOT NULL,
	stage       VARCHAR(64) NOT NULL,
	action      VARCHAR(64) NOT NULL,
	detail      VARCHAR(512) NOT NULL,
	success     VARCHAR(5) NOT NULL,
	created_at  VARCHAR(40) NOT NULL
	)
`, `
CREATE TABLE IF NOT EXISTS recovery_tasks (
	id           INTEGER PRIMARY KEY,
	rotation_id  VARCHAR(64) NOT NULL,
	old_version  INTEGER NOT NULL,
	reason       VARCHAR(512) NOT NULL,
	resolved     VARCHAR(5) NOT NULL,
	created_at   VARCHAR(40) NOT NULL,
	resolved_at  VARCHAR(40)
	)
`}

// Rotation is the persisted state of one key rotation.
type Rotation struct {
	ID            string
	Status        Status
	CurrentStage  Stage
	PreviousStage Stage
	OldVersion    int
	NewVersion    int
	RollbackStage Stage
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// JournalEvent is one persisted audit row.
type JournalEvent struct {
	ID         int64
	RotationID string
	Stage      Stage
	Action     string
	Detail     string
	Success    bool
	CreatedAt  time.Time
}

// RecoveryTask is the manual recovery work item created when destruction has
// already begun.
type RecoveryTask struct {
	ID         int64
	RotationID string
	OldVersion int
	Reason     string
	Resolved   bool
	CreatedAt  time.Time
	ResolvedAt sql.NullTime
}

// Store is the database/sql backed persistence port for rotation state.
type Store struct {
	db *sql.DB
}

// NewStore opens the schema and returns a ready store.
func NewStore(ctx context.Context, db *sql.DB) (*Store, error) {
	for _, stmt := range schemaStatements {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			return nil, err
		}
	}
	return &Store{db: db}, nil
}

const insertRotation = `INSERT INTO rotations
	(id, status, current_stage, previous_stage, old_version, new_version, rollback_stage, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`

// CreateRotation inserts a new rotation row.
func (s *Store) CreateRotation(ctx context.Context, r *Rotation) error {
	now := time.Now().UTC()
	r.CreatedAt, r.UpdatedAt = now, now
	_, err := s.db.ExecContext(ctx, insertRotation,
		r.ID, string(r.Status), string(r.CurrentStage), string(r.PreviousStage),
		r.OldVersion, r.NewVersion, string(r.RollbackStage),
		r.CreatedAt.Format(time.RFC3339Nano), r.UpdatedAt.Format(time.RFC3339Nano))
	return err
}

const updateRotation = `UPDATE rotations SET
	status = ?, current_stage = ?, previous_stage = ?, rollback_stage = ?, updated_at = ?
	WHERE id = ?`

// SaveRotation persists the mutable fields of a rotation inside the caller's
// transaction boundary (or directly when no transaction is open).
func (s *Store) SaveRotation(ctx context.Context, r *Rotation) error {
	r.UpdatedAt = time.Now().UTC()
	_, err := s.db.ExecContext(ctx, updateRotation,
		string(r.Status), string(r.CurrentStage), string(r.PreviousStage),
		string(r.RollbackStage), r.UpdatedAt.Format(time.RFC3339Nano), r.ID)
	return err
}

const selectRotation = `SELECT id, status, current_stage, previous_stage, old_version,
	new_version, rollback_stage, created_at, updated_at FROM rotations WHERE id = ?`

// GetRotation loads one rotation by ID.
func (s *Store) GetRotation(ctx context.Context, id string) (*Rotation, error) {
	row := s.db.QueryRowContext(ctx, selectRotation, id)
	r := &Rotation{}
	var status, current, previous, rollback, createdAt, updatedAt string
	err := row.Scan(&r.ID, &status, &current, &previous, &r.OldVersion,
		&r.NewVersion, &rollback, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRotationNotFound
	}
	if err != nil {
		return nil, err
	}
	r.Status = Status(status)
	r.CurrentStage = Stage(current)
	r.PreviousStage = Stage(previous)
	r.RollbackStage = Stage(rollback)
	r.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdAt)
	r.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedAt)
	return r, nil
}

// ErrRotationNotFound indicates an unknown rotation ID.
var ErrRotationNotFound = errors.New("rotation: rotation not found")

const listRotations = `SELECT id, status, current_stage, previous_stage, old_version,
	new_version, rollback_stage, created_at, updated_at FROM rotations ORDER BY created_at DESC`

// ListRotations returns all rotations, newest first.
func (s *Store) ListRotations(ctx context.Context) ([]*Rotation, error) {
	rows, err := s.db.QueryContext(ctx, listRotations)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Rotation
	for rows.Next() {
		r := &Rotation{}
		var status, current, previous, rollback, createdAt, updatedAt string
		if err := rows.Scan(&r.ID, &status, &current, &previous, &r.OldVersion,
			&r.NewVersion, &rollback, &createdAt, &updatedAt); err != nil {
			return nil, err
		}
		r.Status = Status(status)
		r.CurrentStage = Stage(current)
		r.PreviousStage = Stage(previous)
		r.RollbackStage = Stage(rollback)
		r.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdAt)
		r.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedAt)
		out = append(out, r)
	}
	return out, rows.Err()
}
