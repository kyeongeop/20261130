// Package store owns the SQL schema and persistence operations for the
// expiration-notification console. All access goes through database/sql
// against the bundled keyfile driver.
package store

import (
	"database/sql"
	"errors"
	"time"
)

// ErrNotFound is returned when no row matches the query.
var ErrNotFound = errors.New("store: record not found")

// Key is a managed secret with its rotation deadline metadata.
type Key struct {
	ID              int64
	Name            string
	Owner           string
	SecretCipher    string
	Severity        string
	RotationLeadSec int64
	ExpiresAt       time.Time
	RotatedAt       sql.NullTime
	CreatedAt       time.Time
}

// Reminder is one scheduled or processed notification for a key.
type Reminder struct {
	ID          int64
	KeyID       int64
	Kind        string
	Status      string
	ScheduledAt time.Time
	DeliveredAt sql.NullTime
	Message     string
	CreatedAt   time.Time
}

// Acknowledgment records an owner silence action for audit purposes.
type Acknowledgment struct {
	ID           int64
	KeyID        int64
	Owner        string
	RequestedSec int64
	GrantedSec   int64
	SilenceUntil time.Time
	CreatedAt    time.Time
}

// Store wraps the database handle.
type Store struct {
	db *sql.DB
}

// New opens the keyfile database at path and ensures the schema exists.
func New(db *sql.DB) *Store {
	return &Store{db: db}
}

// Migrate creates all tables; statements are idempotent.
func (s *Store) Migrate() error {
	stmts := []string{
		`CREATE TABLE keys (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT,
			owner TEXT,
			secret_cipher TEXT,
			severity TEXT,
			rotation_lead_sec INTEGER,
			expires_at TEXT,
			rotated_at TEXT,
			created_at TEXT
		)`,
		`CREATE TABLE reminders (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			key_id INTEGER,
			kind TEXT,
			status TEXT,
			scheduled_at TEXT,
			delivered_at TEXT,
			message TEXT,
			created_at TEXT
		)`,
		`CREATE TABLE acknowledgments (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			key_id INTEGER,
			owner TEXT,
			requested_sec INTEGER,
			granted_sec INTEGER,
			silence_until TEXT,
			created_at TEXT
		)`,
	}
	for _, stmt := range stmts {
		if _, err := s.db.Exec(stmt); err != nil {
			return err
		}
	}
	return nil
}

// DB exposes the underlying handle for callers that need raw access.
func (s *Store) DB() *sql.DB { return s.db }

func ts(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func parseTS(raw string) (time.Time, error) {
	if raw == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339Nano, raw)
}
