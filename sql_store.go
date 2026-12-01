package rotation

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"
)

// SQLStore is a database/sql adapter without a driver dependency. Callers can
// register any driver and run Migrate before constructing the service.
type SQLStore struct {
	db *sql.DB
}

func NewSQLStore(db *sql.DB) *SQLStore {
	return &SQLStore{db: db}
}

func (s *SQLStore) Migrate(ctx context.Context) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS rotation_plans (
			id TEXT PRIMARY KEY,
			lineage_id TEXT NOT NULL,
			version BIGINT NOT NULL,
			name TEXT NOT NULL,
			steps TEXT NOT NULL,
			metadata TEXT NOT NULL,
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS rotation_environments (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			current_plan_id TEXT NOT NULL,
			current_plan_version BIGINT NOT NULL,
			current_key_id TEXT NOT NULL,
			current_key_version BIGINT NOT NULL,
			paused BOOLEAN NOT NULL,
			sync_status TEXT NOT NULL,
			sync_source TEXT NOT NULL,
			last_sync_at TEXT NOT NULL,
			out_of_sync_since TEXT NOT NULL,
			history TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS rotation_keys (
			id TEXT PRIMARY KEY,
			environment TEXT NOT NULL,
			plan_id TEXT NOT NULL,
			version BIGINT NOT NULL,
			fingerprint TEXT NOT NULL,
			status TEXT NOT NULL,
			created_at TEXT NOT NULL,
			retired_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS rotation_events (
			id TEXT PRIMARY KEY,
			at TEXT NOT NULL,
			environment TEXT NOT NULL,
			type TEXT NOT NULL,
			message TEXT NOT NULL
		)`,
	}
	for _, statement := range statements {
		if _, err := s.db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("migrate rotation schema: %w", err)
		}
	}
	return nil
}

func (s *SQLStore) SaveEnvironment(ctx context.Context, environment Environment) error {
	history, err := json.Marshal(environment.History)
	if err != nil {
		return fmt.Errorf("encode environment history: %w", err)
	}
	args := []any{
		environment.Name,
		environment.CurrentPlanID,
		environment.CurrentPlanVersion,
		environment.CurrentKeyID,
		environment.CurrentKeyVersion,
		environment.Paused,
		string(environment.SyncStatus),
		environment.SyncSource,
		formatTime(environment.LastSyncAt),
		formatTime(environment.OutOfSyncSince),
		string(history),
		timeText(environment.UpdatedAt),
	}
	query := `UPDATE rotation_environments SET
		name = $1, current_plan_id = $2, current_plan_version = $3,
		current_key_id = $4, current_key_version = $5, paused = $6,
		sync_status = $7, sync_source = $8, last_sync_at = $9,
		out_of_sync_since = $10, history = $11, updated_at = $12
		WHERE id = $13`
	result, err := s.db.ExecContext(ctx, query, append(args, environment.ID)...)
	if err != nil {
		return fmt.Errorf("update environment: %w", err)
	}
	if affected, _ := result.RowsAffected(); affected > 0 {
		return nil
	}
	query = `INSERT INTO rotation_environments
		(name, current_plan_id, current_plan_version, current_key_id,
		current_key_version, paused, sync_status, sync_source, last_sync_at,
		out_of_sync_since, history, updated_at, id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`
	if _, err := s.db.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("insert environment: %w", err)
	}
	return nil
}

func (s *SQLStore) GetEnvironment(ctx context.Context, id string) (Environment, error) {
	query := `SELECT name, current_plan_id, current_plan_version, current_key_id,
		current_key_version, paused, sync_status, sync_source, last_sync_at,
		out_of_sync_since, history, updated_at
		FROM rotation_environments WHERE id = $1`
	var (
		environment                  Environment
		paused                       bool
		syncStatus, history, updated string
		syncSource                   string
		lastSyncAt, outOfSyncSince   string
	)
	err := s.db.QueryRowContext(ctx, query, id).Scan(
		&environment.Name,
		&environment.CurrentPlanID,
		&environment.CurrentPlanVersion,
		&environment.CurrentKeyID,
		&environment.CurrentKeyVersion,
		&paused,
		&syncStatus,
		&syncSource,
		&lastSyncAt,
		&outOfSyncSince,
		&history,
		&updated,
	)
	if err != nil {
		if err == sql.ErrNoRows {
			return Environment{}, fmt.Errorf("%w: environment %q", ErrNotFound, id)
		}
		return Environment{}, fmt.Errorf("query environment: %w", err)
	}
	environment.ID = id
	environment.Paused = paused
	environment.SyncStatus = SyncStatus(syncStatus)
	environment.SyncSource = syncSource
	environment.LastSyncAt, err = parseTimePointer(lastSyncAt)
	if err != nil {
		return Environment{}, fmt.Errorf("decode environment last sync time: %w", err)
	}
	environment.OutOfSyncSince, err = parseTimePointer(outOfSyncSince)
	if err != nil {
		return Environment{}, fmt.Errorf("decode environment out-of-sync time: %w", err)
	}
	if err := json.Unmarshal([]byte(history), &environment.History); err != nil {
		return Environment{}, fmt.Errorf("decode environment history: %w", err)
	}
	environment.UpdatedAt, err = parseTime(updated)
	if err != nil {
		return Environment{}, fmt.Errorf("decode environment update time: %w", err)
	}
	return environment, nil
}

func (s *SQLStore) ListEnvironments(ctx context.Context) ([]Environment, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM rotation_environments ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("query environments: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan environment: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate environments: %w", err)
	}
	result := make([]Environment, 0, len(ids))
	for _, id := range ids {
		environment, err := s.GetEnvironment(ctx, id)
		if err != nil {
			return nil, err
		}
		result = append(result, environment)
	}
	return result, nil
}

func timeText(value time.Time) string {
	return value.UTC().Format(time.RFC3339Nano)
}

func formatTime(value *time.Time) string {
	if value == nil {
		return ""
	}
	return timeText(*value)
}

func parseTime(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339Nano, value)
}

func parseTimePointer(value string) (*time.Time, error) {
	parsed, err := parseTime(value)
	if err != nil || parsed.IsZero() {
		return nil, err
	}
	return &parsed, nil
}
