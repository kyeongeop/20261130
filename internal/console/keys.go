package console

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
)

func (s *Store) ListKeys(ctx context.Context) ([]Key, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, environment, fingerprint, status, rotation_window_days,
			created_at, rotated_at, destroyed_at
		FROM keys ORDER BY status ASC, name ASC`)
	if err != nil {
		return nil, fmt.Errorf("list keys: %w", err)
	}
	defer rows.Close()

	var keys []Key
	for rows.Next() {
		key, err := scanKey(rows)
		if err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate keys: %w", err)
	}
	if keys == nil {
		keys = []Key{}
	}
	return keys, nil
}

type rowScanner interface {
	Scan(...any) error
}

func scanKey(row rowScanner) (Key, error) {
	var key Key
	var created, rotated int64
	var destroyed sql.NullInt64
	if err := row.Scan(&key.ID, &key.Name, &key.Environment, &key.Fingerprint,
		&key.Status, &key.RotationWindowDays, &created, &rotated, &destroyed); err != nil {
		return Key{}, fmt.Errorf("scan key: %w", err)
	}
	key.CreatedAt = fromUnix(created)
	key.RotatedAt = fromUnix(rotated)
	key.DestroyedAt = nullTime(destroyed)
	return key, nil
}

func (s *Store) GetKey(ctx context.Context, id string) (Key, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, name, environment, fingerprint, status, rotation_window_days,
			created_at, rotated_at, destroyed_at
		FROM keys WHERE id = ?`, id)
	key, err := scanKey(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Key{}, ErrNotFound
		}
		return Key{}, err
	}
	return key, nil
}

func (s *Store) SeedDemoKeys(ctx context.Context) error {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM keys`).Scan(&count); err != nil {
		return fmt.Errorf("count keys: %w", err)
	}
	if count > 0 {
		return nil
	}
	now := unixTime(s.Now().UTC())
	for _, demo := range []struct {
		id   string
		name string
	}{
		{"key-prod-signing", "production-signing"},
		{"key-prod-encryption", "production-encryption"},
	} {
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			return fmt.Errorf("generate demo fingerprint: %w", err)
		}
		sum := sha256.Sum256(raw)
		fingerprint := "sha256:" + hex.EncodeToString(sum[:])
		_, err := s.db.ExecContext(ctx, `
			INSERT INTO keys(id, name, environment, fingerprint, status,
				rotation_window_days, created_at, rotated_at)
			VALUES (?, ?, 'production', ?, 'active', ?, ?, ?)`,
			demo.id, demo.name, fingerprint, defaultRotationDays, now, now)
		if err != nil {
			return fmt.Errorf("seed demo key: %w", err)
		}
	}
	return nil
}

func (s *Store) RotateKey(ctx context.Context, actor User, keyID string) (Key, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Key{}, fmt.Errorf("begin key rotation: %w", err)
	}
	defer tx.Rollback()

	key, err := scanKey(tx.QueryRowContext(ctx, `
		SELECT id, name, environment, fingerprint, status, rotation_window_days,
			created_at, rotated_at, destroyed_at
		FROM keys WHERE id = ?`, keyID))
	if err != nil {
		return Key{}, ErrNotFound
	}
	if key.Status != "active" {
		return Key{}, ErrConflict
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return Key{}, fmt.Errorf("generate key fingerprint: %w", err)
	}
	sum := sha256.Sum256(raw)
	key.Fingerprint = "sha256:" + hex.EncodeToString(sum[:])
	key.RotatedAt = s.Now().UTC()
	if _, err := tx.ExecContext(ctx, `
		UPDATE keys SET fingerprint = ?, rotated_at = ? WHERE id = ?`,
		key.Fingerprint, unixTime(key.RotatedAt), key.ID); err != nil {
		return Key{}, fmt.Errorf("rotate key: %w", err)
	}
	if err := s.appendAudit(ctx, tx, actor, ActionRotateKey, "key", key.ID, "success",
		map[string]any{"fingerprint": key.Fingerprint}, false); err != nil {
		return Key{}, err
	}
	if err := tx.Commit(); err != nil {
		return Key{}, fmt.Errorf("commit key rotation: %w", err)
	}
	return key, nil
}

func (s *Store) AuditEnabled(ctx context.Context) (bool, error) {
	return s.auditEnabled(ctx, s.db)
}
