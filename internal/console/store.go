package console

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct {
	db  *sql.DB
	Now func() time.Time
}

func OpenStore(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		path = filepath.Join("data", "key-console.db")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve database path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o750); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}

	dsn := "file:" + filepath.ToSlash(abs) +
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	s := &Store{db: db, Now: time.Now}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) DB() *sql.DB { return s.db }

func (s *Store) migrate(ctx context.Context) error {
	const schema = `
CREATE TABLE IF NOT EXISTS users (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	username TEXT NOT NULL UNIQUE COLLATE NOCASE,
	password_hash TEXT NOT NULL,
	role TEXT NOT NULL CHECK (role IN ('admin')),
	created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS sessions (
	token_hash BLOB PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	csrf_token TEXT NOT NULL,
	expires_at INTEGER NOT NULL,
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS sessions_expires_at ON sessions(expires_at);

CREATE TABLE IF NOT EXISTS keys (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	environment TEXT NOT NULL CHECK (environment IN ('production')),
	fingerprint TEXT NOT NULL,
	status TEXT NOT NULL CHECK (status IN ('active', 'destroyed')),
	rotation_window_days INTEGER NOT NULL CHECK (rotation_window_days > 0),
	created_at INTEGER NOT NULL,
	rotated_at INTEGER NOT NULL,
	destroyed_at INTEGER,
	destroyed_by INTEGER REFERENCES users(id)
);

CREATE TABLE IF NOT EXISTS settings (
	name TEXT PRIMARY KEY,
	value TEXT NOT NULL,
	updated_at INTEGER NOT NULL,
	updated_by INTEGER REFERENCES users(id)
);

CREATE TABLE IF NOT EXISTS approvals (
	id TEXT PRIMARY KEY,
	action TEXT NOT NULL CHECK (action IN (
		'key.destroy', 'rotation.shorten', 'audit.disable'
	)),
	target_type TEXT NOT NULL,
	target_id TEXT NOT NULL DEFAULT '',
	payload TEXT NOT NULL DEFAULT '{}',
	reason TEXT NOT NULL,
	status TEXT NOT NULL CHECK (status IN (
		'pending', 'approved', 'rejected', 'executed', 'expired', 'cancelled'
	)),
	requested_by INTEGER NOT NULL REFERENCES users(id),
	requested_at INTEGER NOT NULL,
	expires_at INTEGER NOT NULL,
	approved_by INTEGER REFERENCES users(id),
	approved_at INTEGER,
	approval_expires_at INTEGER,
	executed_by INTEGER REFERENCES users(id),
	executed_at INTEGER,
	decision_note TEXT NOT NULL DEFAULT '',
	CHECK (approved_by IS NULL OR approved_by <> requested_by),
	CHECK (executed_by IS NULL OR executed_by = requested_by)
);
CREATE INDEX IF NOT EXISTS approvals_status_requested ON approvals(status, requested_at DESC);
CREATE INDEX IF NOT EXISTS approvals_requested_by ON approvals(requested_by);

CREATE TABLE IF NOT EXISTS audit_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	occurred_at INTEGER NOT NULL,
	actor_id INTEGER REFERENCES users(id),
	actor_name TEXT NOT NULL,
	action TEXT NOT NULL,
	object_type TEXT NOT NULL,
	object_id TEXT NOT NULL,
	outcome TEXT NOT NULL,
	detail TEXT NOT NULL,
	prev_hash TEXT NOT NULL,
	hash TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS audit_events_occurred ON audit_events(occurred_at DESC, id DESC);

INSERT OR IGNORE INTO settings(name, value, updated_at)
VALUES ('audit_enabled', 'true', CAST(strftime('%s', 'now') AS INTEGER));
`
	if _, err := s.db.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}
	return nil
}

func unixTime(t time.Time) int64 { return t.UTC().Unix() }

func fromUnix(v int64) time.Time { return time.Unix(v, 0).UTC() }

func nullTime(v sql.NullInt64) *time.Time {
	if !v.Valid {
		return nil
	}
	t := fromUnix(v.Int64)
	return &t
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
