package inventory

import (
	"fmt"
	"time"
)

// rowScanner is implemented by both *sql.Row and *sql.Rows.
type rowScanner interface {
	Scan(dest ...any) error
}

func scanRecord(scanner rowScanner) (KeyRecord, error) {
	var (
		record                        KeyRecord
		lastAccessedRaw, updatedAtRaw string
	)
	err := scanner.Scan(
		&record.ID, &record.Service, &record.KeyID, &record.Purpose,
		&record.Algorithm, &record.Version, &record.Owner, &record.Environment,
		&record.Fingerprint, &lastAccessedRaw, &updatedAtRaw,
	)
	if err != nil {
		return KeyRecord{}, err
	}
	if record.LastAccessed, err = time.Parse(timeLayout, lastAccessedRaw); err != nil {
		return KeyRecord{}, fmt.Errorf("inventory: parse last_accessed: %w", err)
	}
	if record.UpdatedAt, err = time.Parse(timeLayout, updatedAtRaw); err != nil {
		return KeyRecord{}, fmt.Errorf("inventory: parse updated_at: %w", err)
	}
	return record, nil
}
