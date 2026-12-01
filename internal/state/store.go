package state

import (
	"database/sql"
	"fmt"
	"time"

	"rotctl/internal/checklist"
)

// Key lifecycle states. Transitions only move forward along this chain;
// moving back to StateActive requires an explicit, manual forced
// reactivation and is never performed by cleanup.
const (
	StateActive       = "active"
	StateDeactivating = "deactivating"
	StateDeactivated  = "deactivated"
	StateRetired      = "retired"
)

var forwardRank = map[string]int{
	StateActive:       0,
	StateDeactivating: 1,
	StateDeactivated:  2,
	StateRetired:      3,
}

// Store wraps a *sql.DB opened with the embedded "rotstate" driver.
type Store struct {
	db *sql.DB
}

// Open opens (creating if needed) the state database at path.
func Open(path string) (*Store, error) {
	db, err := sql.Open("rotstate", path)
	if err != nil {
		return nil, err
	}
	s := &Store{db: db}
	for _, ddl := range []string{
		`CREATE TABLE IF NOT EXISTS keys (id TEXT PRIMARY KEY, state TEXT, updated_at TEXT)`,
		`CREATE TABLE IF NOT EXISTS items (id TEXT PRIMARY KEY, file TEXT, line INTEGER, kind TEXT, matched TEXT, status TEXT, error TEXT, updated_at TEXT)`,
	} {
		if _, err := db.Exec(ddl); err != nil {
			db.Close()
			return nil, fmt.Errorf("state: init schema: %w", err)
		}
	}
	return s, nil
}

// Close closes the underlying database.
func (s *Store) Close() error { return s.db.Close() }

func now() string { return time.Now().UTC().Format(time.RFC3339) }

// EnsureKey inserts the key in the given state if it is not tracked yet.
func (s *Store) EnsureKey(id, state string) error {
	_, err := s.KeyState(id)
	if err == nil {
		return nil
	}
	_, err = s.db.Exec(`INSERT INTO keys (id, state, updated_at) VALUES (?, ?, ?)`, id, state, now())
	return err
}

// KeyState returns the current state of a key.
func (s *Store) KeyState(id string) (string, error) {
	var keyState string
	err := s.db.QueryRow(`SELECT state FROM keys WHERE id = ?`, id).Scan(&keyState)
	return keyState, err
}

// TransitionKey moves a key to a new state. Forward transitions along the
// lifecycle chain are always allowed. Any backward transition — in
// particular reactivating a deactivated key — is rejected unless force is
// set, which only the explicit manual reactivate command may do. Cleanup
// execution never passes force, so a failed cleanup can never reactivate
// an old key.
func (s *Store) TransitionKey(id, to string, force bool) error {
	from, err := s.KeyState(id)
	if err != nil {
		return fmt.Errorf("state: key %q: %w", id, err)
	}
	if forwardRank[to] < forwardRank[from] && !force {
		return fmt.Errorf("state: refusing backward transition %s -> %s for key %q (manual forced reactivation required)", from, to, id)
	}
	res, err := s.db.Exec(`UPDATE keys SET state = ?, updated_at = ? WHERE id = ?`, to, now(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("state: key %q not found", id)
	}
	return nil
}

// RecordItem inserts a checklist item as pending.
func (s *Store) RecordItem(it checklist.Item) error {
	_, err := s.db.Exec(
		`INSERT INTO items (id, file, line, kind, matched, status, error, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		it.ID, it.File, it.Line, it.Kind, it.Matched, it.Status, it.Error, now())
	return err
}

// MarkItem updates the status (and error, if any) of an item.
func (s *Store) MarkItem(id, status, itemErr string) error {
	_, err := s.db.Exec(`UPDATE items SET status = ?, error = ?, updated_at = ? WHERE id = ?`,
		status, itemErr, now(), id)
	return err
}

// Summary returns item counts grouped by status.
func (s *Store) Summary() (map[string]int64, error) {
	rows, err := s.db.Query(`SELECT status, COUNT(*) FROM items GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var status string
		var count int64
		if err := rows.Scan(&status, &count); err != nil {
			return nil, err
		}
		out[status] = count
	}
	return out, rows.Err()
}

// Keys returns all tracked keys and their states.
func (s *Store) Keys() (map[string]string, error) {
	rows, err := s.db.Query(`SELECT id, state FROM keys`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, keyState string
		if err := rows.Scan(&id, &keyState); err != nil {
			return nil, err
		}
		out[id] = keyState
	}
	return out, rows.Err()
}
