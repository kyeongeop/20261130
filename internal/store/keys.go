package store

import (
	"database/sql"
	"errors"
	"time"
)

// CreateKey persists a new key and returns its generated ID.
func (s *Store) CreateKey(k *Key) (int64, error) {
	now := time.Now().UTC()
	k.CreatedAt = now
	res, err := s.db.Exec(
		`INSERT INTO keys (name, owner, secret_cipher, severity, rotation_lead_sec, expires_at, rotated_at, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		k.Name, k.Owner, k.SecretCipher, k.Severity, k.RotationLeadSec,
		ts(k.ExpiresAt), "", ts(now),
	)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	k.ID = id
	return id, nil
}

// GetKey loads a single key by ID.
func (s *Store) GetKey(id int64) (*Key, error) {
	row := s.db.QueryRow(
		`SELECT id, name, owner, secret_cipher, severity, rotation_lead_sec,
		        expires_at, rotated_at, created_at
		 FROM keys WHERE id = ?`, id)
	k := &Key{}
	var expiresRaw, rotatedRaw, createdRaw string
	err := row.Scan(
		&k.ID, &k.Name, &k.Owner, &k.SecretCipher, &k.Severity,
		&k.RotationLeadSec, &expiresRaw, &rotatedRaw, &createdRaw,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if k.ExpiresAt, err = parseTS(expiresRaw); err != nil {
		return nil, err
	}
	if rotatedRaw != "" {
		t, perr := parseTS(rotatedRaw)
		if perr != nil {
			return nil, perr
		}
		k.RotatedAt = sql.NullTime{Time: t, Valid: true}
	}
	if k.CreatedAt, err = parseTS(createdRaw); err != nil {
		return nil, err
	}
	return k, nil
}

// ListKeys returns all keys ordered by ID.
func (s *Store) ListKeys() ([]*Key, error) {
	rows, err := s.db.Query(
		`SELECT id, name, owner, secret_cipher, severity, rotation_lead_sec,
		        expires_at, rotated_at, created_at
		 FROM keys ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*Key
	for rows.Next() {
		k := &Key{}
		var expiresRaw, rotatedRaw, createdRaw string
		if err := rows.Scan(
			&k.ID, &k.Name, &k.Owner, &k.SecretCipher, &k.Severity,
			&k.RotationLeadSec, &expiresRaw, &rotatedRaw, &createdRaw,
		); err != nil {
			return nil, err
		}
		if k.ExpiresAt, err = parseTS(expiresRaw); err != nil {
			return nil, err
		}
		if rotatedRaw != "" {
			t, perr := parseTS(rotatedRaw)
			if perr != nil {
				return nil, perr
			}
			k.RotatedAt = sql.NullTime{Time: t, Valid: true}
		}
		if k.CreatedAt, err = parseTS(createdRaw); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

// MarkRotated records the rotation timestamp and closes open reminders so
// the scheduler can build a fresh plan for the new expiry.
func (s *Store) MarkRotated(id int64, at time.Time) error {
	if _, err := s.db.Exec(
		`UPDATE keys SET rotated_at = ? WHERE id = ?`, ts(at), id); err != nil {
		return err
	}
	_, err := s.db.Exec(
		`UPDATE reminders SET status = ? WHERE key_id = ? AND status = ?`,
		"rotated", id, "scheduled")
	return err
}

// UpdateSecret replaces the encrypted key material.
func (s *Store) UpdateSecret(id int64, cipherText string) error {
	_, err := s.db.Exec(
		`UPDATE keys SET secret_cipher = ? WHERE id = ?`, cipherText, id)
	return err
}

// UpdateExpiry replaces the expiry timestamp.
func (s *Store) UpdateExpiry(id int64, expiresAt time.Time) error {
	_, err := s.db.Exec(
		`UPDATE keys SET expires_at = ? WHERE id = ?`, ts(expiresAt), id)
	return err
}
