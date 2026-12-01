package console

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

type auditEntry struct {
	OccurredAt int64          `json:"occurred_at"`
	ActorID    int64          `json:"actor_id"`
	ActorName  string         `json:"actor_name"`
	Action     string         `json:"action"`
	ObjectType string         `json:"object_type"`
	ObjectID   string         `json:"object_id"`
	Outcome    string         `json:"outcome"`
	Detail     map[string]any `json:"detail"`
}

func (s *Store) auditEnabled(ctx context.Context, q queryer) (bool, error) {
	var value string
	err := q.QueryRowContext(ctx, `SELECT value FROM settings WHERE name = ?`, auditDisabledSetting).Scan(&value)
	if err != nil {
		return false, notFound(err)
	}
	return value == "true", nil
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Store) appendAudit(ctx context.Context, tx *sql.Tx, actor User, action, objectType, objectID, outcome string, detail map[string]any, force bool) error {
	if !force {
		enabled, err := s.auditEnabled(ctx, tx)
		if err != nil {
			return fmt.Errorf("read audit setting: %w", err)
		}
		if !enabled {
			return nil
		}
	}
	if detail == nil {
		detail = map[string]any{}
	}
	entry := auditEntry{
		OccurredAt: unixTime(s.Now().UTC()),
		ActorID:    actor.ID,
		ActorName:  actor.Username,
		Action:     action,
		ObjectType: objectType,
		ObjectID:   objectID,
		Outcome:    outcome,
		Detail:     detail,
	}
	canonical, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("encode audit event: %w", err)
	}
	detailJSON, err := json.Marshal(detail)
	if err != nil {
		return fmt.Errorf("encode audit detail: %w", err)
	}
	var prev string
	if err := tx.QueryRowContext(ctx, `SELECT hash FROM audit_events ORDER BY id DESC LIMIT 1`).Scan(&prev); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("read previous audit hash: %w", err)
	}
	sum := sha256.Sum256(append([]byte(prev+"|"), canonical...))
	hash := hex.EncodeToString(sum[:])
	_, err = tx.ExecContext(ctx, `
		INSERT INTO audit_events(
			occurred_at, actor_id, actor_name, action, object_type,
			object_id, outcome, detail, prev_hash, hash
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.OccurredAt, actor.ID, actor.Username, action, objectType,
		objectID, outcome, string(detailJSON), prev, hash)
	if err != nil {
		return fmt.Errorf("append audit event: %w", err)
	}
	return nil
}

func (s *Store) ListAudit(ctx context.Context) (AuditResult, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, occurred_at, actor_id, actor_name, action, object_type,
			object_id, outcome, detail, prev_hash, hash
		FROM audit_events ORDER BY id ASC`)
	if err != nil {
		return AuditResult{}, fmt.Errorf("list audit events: %w", err)
	}
	defer rows.Close()

	var events []AuditEvent
	previous := ""
	integrity := "ok"
	for rows.Next() {
		var event AuditEvent
		var actorID sql.NullInt64
		var occurred int64
		var detail string
		if err := rows.Scan(&event.ID, &occurred, &actorID, &event.Actor.Username,
			&event.Action, &event.ObjectType, &event.ObjectID, &event.Outcome,
			&detail, &event.PrevHash, &event.Hash); err != nil {
			return AuditResult{}, fmt.Errorf("scan audit event: %w", err)
		}
		event.OccurredAt = fromUnix(occurred)
		if actorID.Valid {
			event.Actor.ID = actorID.Int64
		}
		if err := json.Unmarshal([]byte(detail), &event.Detail); err != nil {
			event.Detail = map[string]any{"raw": detail}
			integrity = "broken"
		}
		if event.PrevHash != previous {
			integrity = "broken"
		}
		expected := auditHash(event, detail)
		if expected != event.Hash {
			integrity = "broken"
		}
		previous = event.Hash
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return AuditResult{}, fmt.Errorf("iterate audit events: %w", err)
	}
	for left, right := 0, len(events)-1; left < right; left, right = left+1, right-1 {
		events[left], events[right] = events[right], events[left]
	}
	if events == nil {
		events = []AuditEvent{}
	}
	return AuditResult{Events: events, Integrity: integrity}, nil
}

func auditHash(event AuditEvent, canonicalDetail string) string {
	entry := struct {
		OccurredAt int64           `json:"occurred_at"`
		ActorID    int64           `json:"actor_id"`
		ActorName  string          `json:"actor_name"`
		Action     string          `json:"action"`
		ObjectType string          `json:"object_type"`
		ObjectID   string          `json:"object_id"`
		Outcome    string          `json:"outcome"`
		Detail     json.RawMessage `json:"detail"`
	}{
		OccurredAt: unixTime(event.OccurredAt),
		ActorID:    event.Actor.ID,
		ActorName:  event.Actor.Username,
		Action:     event.Action,
		ObjectType: event.ObjectType,
		ObjectID:   event.ObjectID,
		Outcome:    event.Outcome,
		Detail:     json.RawMessage(canonicalDetail),
	}
	canonical, err := json.Marshal(entry)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(append([]byte(event.PrevHash+"|"), canonical...))
	return hex.EncodeToString(sum[:])
}
