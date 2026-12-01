package rotation

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

const insertEvent = `INSERT INTO rotation_events
	(rotation_id, stage, action, detail, success, created_at)
	VALUES (?, ?, ?, ?, ?, ?)`

// AppendEvent writes one journal entry.
func (s *Store) AppendEvent(ctx context.Context, ev JournalEvent) (int64, error) {
	createdAt := time.Now().UTC()
	ev.CreatedAt = createdAt
	res, err := s.db.ExecContext(ctx, insertEvent,
		ev.RotationID, string(ev.Stage), ev.Action, ev.Detail,
		boolText(ev.Success), createdAt.Format(time.RFC3339Nano))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

const listEvents = `SELECT id, rotation_id, stage, action, detail, success, created_at
	FROM rotation_events WHERE rotation_id = ? ORDER BY id ASC`

// ListEvents returns the full journal of a rotation.
func (s *Store) ListEvents(ctx context.Context, rotationID string) ([]*JournalEvent, error) {
	rows, err := s.db.QueryContext(ctx, listEvents, rotationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*JournalEvent
	for rows.Next() {
		ev := &JournalEvent{}
		var stage, success, createdAt string
		if err := rows.Scan(&ev.ID, &ev.RotationID, &stage, &ev.Action,
			&ev.Detail, &success, &createdAt); err != nil {
			return nil, err
		}
		ev.Stage = Stage(stage)
		ev.Success = success == "true"
		ev.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdAt)
		out = append(out, ev)
	}
	return out, rows.Err()
}

const insertRecovery = `INSERT INTO recovery_tasks
	(rotation_id, old_version, reason, resolved, created_at, resolved_at)
	VALUES (?, ?, ?, ?, ?, ?)`

// CreateRecoveryTask opens a manual recovery work item.
func (s *Store) CreateRecoveryTask(ctx context.Context, task *RecoveryTask) (int64, error) {
	task.CreatedAt = time.Now().UTC()
	task.Resolved = false
	res, err := s.db.ExecContext(ctx, insertRecovery,
		task.RotationID, task.OldVersion, task.Reason,
		boolText(task.Resolved), task.CreatedAt.Format(time.RFC3339Nano), nil)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	task.ID = id
	return task.ID, nil
}

const selectRecovery = `SELECT id, rotation_id, old_version, reason, resolved, created_at, resolved_at
	FROM recovery_tasks WHERE rotation_id = ? ORDER BY id DESC LIMIT 1`

// GetRecoveryTask returns the latest recovery task for a rotation.
func (s *Store) GetRecoveryTask(ctx context.Context, rotationID string) (*RecoveryTask, error) {
	row := s.db.QueryRowContext(ctx, selectRecovery, rotationID)
	task := &RecoveryTask{}
	var resolved, createdAt string
	var resolvedAt sql.NullString
	err := row.Scan(&task.ID, &task.RotationID, &task.OldVersion, &task.Reason,
		&resolved, &createdAt, &resolvedAt)
	if err == sql.ErrNoRows {
		return nil, ErrNoRecoveryTask
	}
	if err != nil {
		return nil, err
	}
	task.Resolved = resolved == "true"
	task.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdAt)
	if resolvedAt.Valid && resolvedAt.String != "" {
		if t, perr := time.Parse(time.RFC3339Nano, resolvedAt.String); perr == nil {
			task.ResolvedAt = sql.NullTime{Time: t, Valid: true}
		}
	}
	return task, nil
}

const resolveRecovery = `UPDATE recovery_tasks SET resolved = ?, resolved_at = ? WHERE id = ?`

// ResolveRecoveryTask marks a recovery task as handled by an operator.
func (s *Store) ResolveRecoveryTask(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, resolveRecovery,
		boolText(true), time.Now().UTC().Format(time.RFC3339Nano), id)
	return err
}

// ErrNoRecoveryTask indicates no manual recovery item exists.
var ErrNoRecoveryTask = errors.New("rotation: no manual recovery task for rotation")

func boolText(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
