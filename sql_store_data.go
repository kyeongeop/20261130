package rotation

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

func (s *SQLStore) SavePlan(ctx context.Context, plan Plan) error {
	steps, err := json.Marshal(plan.Steps)
	if err != nil {
		return fmt.Errorf("encode plan steps: %w", err)
	}
	metadata := plan.Metadata
	if metadata == nil {
		metadata = map[string]string{}
	}
	encodedMetadata, err := json.Marshal(metadata)
	if err != nil {
		return fmt.Errorf("encode plan metadata: %w", err)
	}
	args := []any{
		plan.LineageID,
		plan.Version,
		plan.Name,
		string(steps),
		string(encodedMetadata),
		timeText(plan.CreatedAt),
	}
	query := `UPDATE rotation_plans SET lineage_id = $1, version = $2, name = $3,
		steps = $4, metadata = $5, created_at = $6 WHERE id = $7`
	result, err := s.db.ExecContext(ctx, query, append(args, plan.ID)...)
	if err != nil {
		return fmt.Errorf("update plan: %w", err)
	}
	if affected, _ := result.RowsAffected(); affected > 0 {
		return nil
	}
	query = `INSERT INTO rotation_plans
		(lineage_id, version, name, steps, metadata, created_at, id)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`
	if _, err := s.db.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("insert plan: %w", err)
	}
	return nil
}

func (s *SQLStore) GetPlan(ctx context.Context, id string) (Plan, error) {
	query := `SELECT lineage_id, version, name, steps, metadata, created_at
		FROM rotation_plans WHERE id = $1`
	var (
		plan                       Plan
		steps, metadata, createdAt string
	)
	err := s.db.QueryRowContext(ctx, query, id).Scan(
		&plan.LineageID,
		&plan.Version,
		&plan.Name,
		&steps,
		&metadata,
		&createdAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return Plan{}, fmt.Errorf("%w: plan %q", ErrNotFound, id)
		}
		return Plan{}, fmt.Errorf("query plan: %w", err)
	}
	plan.ID = id
	if err := json.Unmarshal([]byte(steps), &plan.Steps); err != nil {
		return Plan{}, fmt.Errorf("decode plan steps: %w", err)
	}
	if err := json.Unmarshal([]byte(metadata), &plan.Metadata); err != nil {
		return Plan{}, fmt.Errorf("decode plan metadata: %w", err)
	}
	plan.CreatedAt, err = parseTime(createdAt)
	if err != nil {
		return Plan{}, fmt.Errorf("decode plan creation time: %w", err)
	}
	return plan, nil
}

func (s *SQLStore) SaveKeyVersion(ctx context.Context, key KeyVersion) error {
	args := []any{
		key.Environment,
		key.PlanID,
		key.Version,
		key.Fingerprint,
		string(key.Status),
		timeText(key.CreatedAt),
		formatTime(key.RetiredAt),
	}
	query := `UPDATE rotation_keys SET environment = $1, plan_id = $2,
		version = $3, fingerprint = $4, status = $5, created_at = $6,
		retired_at = $7 WHERE id = $8`
	result, err := s.db.ExecContext(ctx, query, append(args, key.ID)...)
	if err != nil {
		return fmt.Errorf("update key version: %w", err)
	}
	if affected, _ := result.RowsAffected(); affected > 0 {
		return nil
	}
	query = `INSERT INTO rotation_keys
		(environment, plan_id, version, fingerprint, status, created_at,
		retired_at, id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`
	if _, err := s.db.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("insert key version: %w", err)
	}
	return nil
}

func (s *SQLStore) GetKeyVersion(ctx context.Context, id string) (KeyVersion, error) {
	query := `SELECT environment, plan_id, version, fingerprint, status,
		created_at, retired_at FROM rotation_keys WHERE id = $1`
	var (
		key                  KeyVersion
		status               string
		createdAt, retiredAt string
	)
	err := s.db.QueryRowContext(ctx, query, id).Scan(
		&key.Environment,
		&key.PlanID,
		&key.Version,
		&key.Fingerprint,
		&status,
		&createdAt,
		&retiredAt,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return KeyVersion{}, fmt.Errorf("%w: key version %q", ErrNotFound, id)
		}
		return KeyVersion{}, fmt.Errorf("query key version: %w", err)
	}
	key.ID = id
	key.Status = KeyStatus(status)
	key.CreatedAt, err = parseTime(createdAt)
	if err != nil {
		return KeyVersion{}, fmt.Errorf("decode key creation time: %w", err)
	}
	key.RetiredAt, err = parseTimePointer(retiredAt)
	if err != nil {
		return KeyVersion{}, fmt.Errorf("decode key retirement time: %w", err)
	}
	return key, nil
}

func (s *SQLStore) ListKeyVersions(ctx context.Context, environment string) ([]KeyVersion, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id FROM rotation_keys WHERE environment = $1 ORDER BY version`, environment)
	if err != nil {
		return nil, fmt.Errorf("query key versions: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan key version: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate key versions: %w", err)
	}
	result := make([]KeyVersion, 0, len(ids))
	for _, id := range ids {
		key, err := s.GetKeyVersion(ctx, id)
		if err != nil {
			return nil, err
		}
		result = append(result, key)
	}
	return result, nil
}

func (s *SQLStore) AppendEvent(ctx context.Context, event AuditEvent) error {
	query := `INSERT INTO rotation_events (id, at, environment, type, message)
		VALUES ($1, $2, $3, $4, $5)`
	if _, err := s.db.ExecContext(ctx, query,
		event.ID, timeText(event.At), event.Environment, event.Type, event.Message); err != nil {
		return fmt.Errorf("insert audit event: %w", err)
	}
	return nil
}

func (s *SQLStore) ListEvents(ctx context.Context, limit int) ([]AuditEvent, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, at, environment, type, message FROM rotation_events
		ORDER BY at DESC, id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, fmt.Errorf("query audit events: %w", err)
	}
	defer rows.Close()
	var events []AuditEvent
	for rows.Next() {
		var (
			event AuditEvent
			at    string
		)
		if err := rows.Scan(&event.ID, &at, &event.Environment, &event.Type, &event.Message); err != nil {
			return nil, fmt.Errorf("scan audit event: %w", err)
		}
		event.At, err = parseTime(at)
		if err != nil {
			return nil, fmt.Errorf("decode audit event time: %w", err)
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate audit events: %w", err)
	}
	for left, right := 0, len(events)-1; left < right; left, right = left+1, right-1 {
		events[left], events[right] = events[right], events[left]
	}
	return events, nil
}
