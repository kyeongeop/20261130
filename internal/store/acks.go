package store

import "time"

// CreateAcknowledgment audits one owner silence action.
func (s *Store) CreateAcknowledgment(a *Acknowledgment) (int64, error) {
	now := time.Now().UTC()
	a.CreatedAt = now
	res, err := s.db.Exec(
		`INSERT INTO acknowledgments
		 (key_id, owner, requested_sec, granted_sec, silence_until, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		a.KeyID, a.Owner, a.RequestedSec, a.GrantedSec,
		ts(a.SilenceUntil), ts(now),
	)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	a.ID = id
	return id, nil
}

// LatestAcknowledgment returns the most recent silence record for a key,
// or nil when the key has never been acknowledged.
func (s *Store) LatestAcknowledgment(keyID int64) (*Acknowledgment, error) {
	rows, err := s.db.Query(
		`SELECT id, key_id, owner, requested_sec, granted_sec, silence_until, created_at
		 FROM acknowledgments WHERE key_id = ? ORDER BY id DESC`, keyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		a := &Acknowledgment{}
		var silenceRaw, createdRaw string
		if err := rows.Scan(
			&a.ID, &a.KeyID, &a.Owner, &a.RequestedSec, &a.GrantedSec,
			&silenceRaw, &createdRaw,
		); err != nil {
			return nil, err
		}
		var err error
		if a.SilenceUntil, err = parseTS(silenceRaw); err != nil {
			return nil, err
		}
		if a.CreatedAt, err = parseTS(createdRaw); err != nil {
			return nil, err
		}
		return a, nil
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return nil, nil
}

// ListAcknowledgments returns the full audit trail for a key.
func (s *Store) ListAcknowledgments(keyID int64) ([]*Acknowledgment, error) {
	rows, err := s.db.Query(
		`SELECT id, key_id, owner, requested_sec, granted_sec, silence_until, created_at
		 FROM acknowledgments WHERE key_id = ? ORDER BY id`, keyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*Acknowledgment
	for rows.Next() {
		a := &Acknowledgment{}
		var silenceRaw, createdRaw string
		if err := rows.Scan(
			&a.ID, &a.KeyID, &a.Owner, &a.RequestedSec, &a.GrantedSec,
			&silenceRaw, &createdRaw,
		); err != nil {
			return nil, err
		}
		var err error
		if a.SilenceUntil, err = parseTS(silenceRaw); err != nil {
			return nil, err
		}
		if a.CreatedAt, err = parseTS(createdRaw); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
