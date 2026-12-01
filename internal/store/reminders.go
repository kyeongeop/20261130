package store

import (
	"database/sql"
	"time"
)

// CreateReminder persists a scheduled reminder and returns its ID.
func (s *Store) CreateReminder(r *Reminder) (int64, error) {
	now := time.Now().UTC()
	r.CreatedAt = now
	res, err := s.db.Exec(
		`INSERT INTO reminders (key_id, kind, status, scheduled_at, delivered_at, message, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		r.KeyID, r.Kind, r.Status, ts(r.ScheduledAt), "", r.Message, ts(now),
	)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	r.ID = id
	return id, nil
}

// ListRemindersByKey returns the reminder history of one key, oldest first.
func (s *Store) ListRemindersByKey(keyID int64) ([]*Reminder, error) {
	rows, err := s.db.Query(
		`SELECT id, key_id, kind, status, scheduled_at, delivered_at, message, created_at
		 FROM reminders WHERE key_id = ? ORDER BY id`, keyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanReminders(rows)
}

// DueReminders returns scheduled reminders at or before now for active keys.
func (s *Store) DueReminders(now time.Time) ([]*Reminder, error) {
	rows, err := s.db.Query(
		`SELECT id, key_id, kind, status, scheduled_at, delivered_at, message, created_at
		 FROM reminders WHERE status = ? ORDER BY id`, "scheduled")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	all, err := scanReminders(rows)
	if err != nil {
		return nil, err
	}
	var due []*Reminder
	for _, r := range all {
		if !r.ScheduledAt.After(now) {
			due = append(due, r)
		}
	}
	return due, nil
}

// HasReminderAt reports whether a reminder already exists for the key at
// that instant, preventing duplicate schedule generation.
func (s *Store) HasReminderAt(keyID int64, at time.Time) (bool, error) {
	existing, err := s.ListRemindersByKey(keyID)
	if err != nil {
		return false, err
	}
	for _, r := range existing {
		if r.ScheduledAt.Equal(at) {
			return true, nil
		}
	}
	return false, nil
}

// UpdateReminderStatus changes the status and optionally the delivery time.
func (s *Store) UpdateReminderStatus(id int64, status string, deliveredAt sql.NullTime) error {
	delivered := ""
	if deliveredAt.Valid {
		delivered = ts(deliveredAt.Time)
	}
	res, err := s.db.Exec(
		`UPDATE reminders SET status = ?, delivered_at = ? WHERE id = ?`,
		status, delivered, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListNotifications returns reminders that actually fired or were
// suppressed, newest first, for the notification feed.
func (s *Store) ListNotifications(limit int) ([]*Reminder, error) {
	rows, err := s.db.Query(
		`SELECT id, key_id, kind, status, scheduled_at, delivered_at, message, created_at
		 FROM reminders ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	all, err := scanReminders(rows)
	if err != nil {
		return nil, err
	}
	var out []*Reminder
	for _, r := range all {
		if r.Status == "delivered" || r.Status == "suppressed" {
			out = append(out, r)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

func scanReminders(rows *sql.Rows) ([]*Reminder, error) {
	var out []*Reminder
	for rows.Next() {
		r := &Reminder{}
		var scheduledRaw, deliveredRaw, createdRaw string
		err := rows.Scan(
			&r.ID, &r.KeyID, &r.Kind, &r.Status,
			&scheduledRaw, &deliveredRaw, &r.Message, &createdRaw,
		)
		if err != nil {
			return nil, err
		}
		if r.ScheduledAt, err = parseTS(scheduledRaw); err != nil {
			return nil, err
		}
		if deliveredRaw != "" {
			t, perr := parseTS(deliveredRaw)
			if perr != nil {
				return nil, perr
			}
			r.DeliveredAt = sql.NullTime{Time: t, Valid: true}
		}
		if r.CreatedAt, err = parseTS(createdRaw); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
