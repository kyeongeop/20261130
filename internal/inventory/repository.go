package inventory

import (
	"database/sql"
	"fmt"
)

// Repository persists key records through database/sql.
type Repository struct {
	db *sql.DB
}

// NewRepository wraps an open database and ensures the inventory table exists.
func NewRepository(db *sql.DB) (*Repository, error) {
	const ddl = `
CREATE TABLE key_inventory (
    id            TEXT PRIMARY KEY,
    service       TEXT NOT NULL,
    key_id        TEXT NOT NULL,
    purpose       TEXT NOT NULL,
    algorithm     TEXT NOT NULL,
    version       INTEGER NOT NULL,
    owner         TEXT NOT NULL,
    environment   TEXT NOT NULL,
    fingerprint   TEXT NOT NULL,
    last_accessed TEXT NOT NULL,
    updated_at    TEXT NOT NULL
)`
	if _, err := db.Exec(ddl); err != nil {
		return nil, fmt.Errorf("inventory: create table: %w", err)
	}
	return &Repository{db: db}, nil
}

const selectColumns = `SELECT id, service, key_id, purpose, algorithm, version,
owner, environment, fingerprint, last_accessed, updated_at
FROM key_inventory`

// List returns every imported key, oldest import first.
func (r *Repository) List() ([]KeyRecord, error) {
	rows, err := r.db.Query(selectColumns)
	if err != nil {
		return nil, fmt.Errorf("inventory: list: %w", err)
	}
	defer rows.Close()

	var records []KeyRecord
	for rows.Next() {
		record, scanErr := scanRecord(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		records = append(records, record)
	}
	return records, rows.Err()
}

// Get returns a single record by its stable identifier.
func (r *Repository) Get(id string) (KeyRecord, error) {
	row := r.db.QueryRow(selectColumns+" WHERE id = ?", id)
	record, err := scanRecord(row)
	if err != nil {
		return KeyRecord{}, err
	}
	return record, nil
}

const upsert = `INSERT OR REPLACE INTO key_inventory
(id, service, key_id, purpose, algorithm, version, owner, environment,
 fingerprint, last_accessed, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

// Upsert inserts a record or replaces the existing record with the same ID.
func (r *Repository) Upsert(record KeyRecord) error {
	_, err := r.db.Exec(
		upsert,
		record.ID, record.Service, record.KeyID, record.Purpose,
		record.Algorithm, record.Version, record.Owner, record.Environment,
		record.Fingerprint,
		record.LastAccessed.Format(timeLayout),
		record.UpdatedAt.Format(timeLayout),
	)
	if err != nil {
		return fmt.Errorf("inventory: upsert %s: %w", record.ID, err)
	}
	return nil
}

// TouchLastAccessed records that a key was used at the given time.
func (r *Repository) TouchLastAccessed(id string, accessed string) error {
	result, err := r.db.Exec(
		"UPDATE key_inventory SET last_accessed = ? WHERE id = ?",
		accessed, id,
	)
	if err != nil {
		return fmt.Errorf("inventory: touch %s: %w", id, err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// Delete removes a record from the inventory.
func (r *Repository) Delete(id string) error {
	_, err := r.db.Exec("DELETE FROM key_inventory WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("inventory: delete %s: %w", id, err)
	}
	return nil
}
