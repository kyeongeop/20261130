// Package store persists normalized evidence through database/sql.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	_ "secretrotation/internal/filedb"
	"secretrotation/internal/model"
)

// Store is the evidence repository.
type Store struct {
	db *sql.DB
}

// Open opens the filedb-backed SQL database at path.
func Open(path string) (*Store, error) {
	db, err := sql.Open("filedb", path)
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

// Close releases the database handle.
func (s *Store) Close() error { return s.db.Close() }

// AddEvidence inserts one evidence record, skipping exact fingerprint
// duplicates for the same service/source to keep ingestion idempotent.
func (s *Store) AddEvidence(ev model.Evidence) (bool, error) {
	if ev.ID == "" {
		return false, errors.New("evidence id is required")
	}
	existing, err := s.count(
		"SELECT COUNT(*) FROM evidence WHERE service = ? AND source = ? AND secret = ?",
		ev.Service, string(ev.Source), ev.Secret,
	)
	if err != nil {
		return false, err
	}
	if existing > 0 {
		duplicate, err := s.duplicateExists(ev)
		if err != nil {
			return false, err
		}
		if duplicate {
			return false, nil
		}
	}
	payload, err := json.Marshal(ev)
	if err != nil {
		return false, err
	}
	_, err = s.db.Exec(
		"INSERT INTO evidence (id, source, origin, observed_at, service, secret, action, usage, payload) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
		ev.ID, string(ev.Source), ev.Origin, ev.ObservedAt, ev.Service,
		ev.Secret, ev.Action, string(ev.Usage), string(payload),
	)
	if err != nil {
		return false, fmt.Errorf("insert evidence: %w", err)
	}
	return true, nil
}

func (s *Store) duplicateExists(ev model.Evidence) (bool, error) {
	rows, err := s.db.Query(
		"SELECT payload FROM evidence WHERE service = ? AND source = ? AND secret = ?",
		ev.Service, string(ev.Source), ev.Secret,
	)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var payload string
		if err := rows.Scan(&payload); err != nil {
			return false, err
		}
		var stored model.Evidence
		if err := json.Unmarshal([]byte(payload), &stored); err != nil {
			continue
		}
		if stored.Fingerprint != "" && stored.Fingerprint == ev.Fingerprint &&
			stored.Usage == ev.Usage && stored.Action == ev.Action {
			return true, nil
		}
	}
	return false, rows.Err()
}

// AllEvidence returns every stored record, ordered by insertion order.
func (s *Store) AllEvidence() ([]model.Evidence, error) {
	return s.query("SELECT payload FROM evidence")
}

// EvidenceForService returns all records mentioning one service.
func (s *Store) EvidenceForService(service string) ([]model.Evidence, error) {
	return s.query("SELECT payload FROM evidence WHERE service = ?", service)
}

// EvidenceForSecret returns all records mentioning one secret.
func (s *Store) EvidenceForSecret(secret string) ([]model.Evidence, error) {
	return s.query("SELECT payload FROM evidence WHERE secret = ?", secret)
}

// Reset deletes all evidence rows.
func (s *Store) Reset() error {
	_, err := s.db.Exec("DELETE FROM evidence")
	return err
}

func (s *Store) count(query string, args ...any) (int, error) {
	var count int
	if err := s.db.QueryRow(query, args...).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (s *Store) query(query string, args ...any) ([]model.Evidence, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.Evidence
	for rows.Next() {
		var payload string
		if err := rows.Scan(&payload); err != nil {
			return nil, err
		}
		var ev model.Evidence
		if err := json.Unmarshal([]byte(payload), &ev); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}
