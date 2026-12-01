package rotation

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"keyrotationconsole/internal/keyring"

	_ "modernc.org/sqlite"
)

type Store struct {
	db     *sql.DB
	cipher *keyring.Cipher
}

func OpenStore(ctx context.Context, dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create data directory: %w", err)
	}
	masterKey, err := keyring.LoadOrCreateMasterKey(filepath.Join(dataDir, "master.key"))
	if err != nil {
		return nil, err
	}
	cipher, err := keyring.NewCipher(masterKey)
	if err != nil {
		return nil, err
	}

	dbPath := filepath.Join(dataDir, "rotation.db")
	file, err := os.OpenFile(dbPath, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("create database file: %w", err)
	}
	if err := file.Close(); err != nil {
		return nil, fmt.Errorf("close database file: %w", err)
	}
	if err := os.Chmod(dbPath, 0o600); err != nil {
		return nil, fmt.Errorf("restrict database permissions: %w", err)
	}
	dsn := "file:" + dbPath +
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	db.SetMaxOpenConns(1)
	store := &Store{db: db, cipher: cipher}
	if err := store.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := store.seed(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate(ctx context.Context) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS key_versions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			key_id TEXT NOT NULL UNIQUE,
			version INTEGER NOT NULL UNIQUE,
			secret_ciphertext TEXT NOT NULL,
			status TEXT NOT NULL,
			created_at TEXT NOT NULL,
			retired_at TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS consumers (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			sort_order INTEGER NOT NULL,
			healthy INTEGER NOT NULL DEFAULT 1,
			write_key_id TEXT NOT NULL REFERENCES key_versions(key_id),
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS read_permissions (
			consumer_id TEXT NOT NULL REFERENCES consumers(id),
			key_id TEXT NOT NULL REFERENCES key_versions(key_id),
			granted_at TEXT NOT NULL,
			revoked_at TEXT,
			PRIMARY KEY (consumer_id, key_id)
		)`,
		`CREATE TABLE IF NOT EXISTS rotations (
			id TEXT PRIMARY KEY,
			old_key_id TEXT NOT NULL REFERENCES key_versions(key_id),
			new_key_id TEXT NOT NULL REFERENCES key_versions(key_id),
			status TEXT NOT NULL,
			batch_size INTEGER NOT NULL,
			observe_seconds INTEGER NOT NULL,
			total_batches INTEGER NOT NULL,
			completed_batches INTEGER NOT NULL DEFAULT 0,
			failed_batch INTEGER,
			observe_until TEXT,
			error TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			completed_at TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS rotation_batches (
			rotation_id TEXT NOT NULL REFERENCES rotations(id),
			batch_no INTEGER NOT NULL,
			consumer_ids TEXT NOT NULL,
			status TEXT NOT NULL,
			started_at TEXT,
			finished_at TEXT,
			error TEXT NOT NULL DEFAULT '',
			PRIMARY KEY (rotation_id, batch_no)
		)`,
		`CREATE TABLE IF NOT EXISTS audit_events (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			at TEXT NOT NULL,
			type TEXT NOT NULL,
			rotation_id TEXT NOT NULL DEFAULT '',
			message TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_events_at ON audit_events(at DESC)`,
	}
	for _, statement := range statements {
		if _, err := s.db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("apply schema: %w", err)
		}
	}
	return nil
}

func (s *Store) seed(ctx context.Context) error {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM key_versions`).Scan(&count); err != nil {
		return fmt.Errorf("count key versions: %w", err)
	}
	if count > 0 {
		return nil
	}

	secret, err := keyring.GenerateSecret()
	if err != nil {
		return err
	}
	keyID, err := keyring.GenerateID("kv_")
	if err != nil {
		return err
	}
	ciphertext, err := s.cipher.Encrypt(secret, keyID)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin seed: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO key_versions (key_id, version, secret_ciphertext, status, created_at)
		 VALUES (?, 1, ?, ?, ?)`, keyID, ciphertext, VersionActive, now); err != nil {
		return fmt.Errorf("seed key version: %w", err)
	}

	for i := 1; i <= 8; i++ {
		consumerID := fmt.Sprintf("consumer-%02d", i)
		name := fmt.Sprintf("订单服务-%02d", i)
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO consumers (id, name, sort_order, healthy, write_key_id, created_at)
			 VALUES (?, ?, ?, 1, ?, ?)`, consumerID, name, i, keyID, now); err != nil {
			return fmt.Errorf("seed consumer: %w", err)
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO read_permissions (consumer_id, key_id, granted_at)
			 VALUES (?, ?, ?)`, consumerID, keyID, now); err != nil {
			return fmt.Errorf("seed read permission: %w", err)
		}
	}
	if err := insertAudit(ctx, tx, now, "system.seeded", "",
		"已初始化 v1 密钥与 8 个消费者"); err != nil {
		return err
	}
	return tx.Commit()
}

func insertAudit(ctx context.Context, tx *sql.Tx, at, eventType, rotationID, message string) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO audit_events (at, type, rotation_id, message) VALUES (?, ?, ?, ?)`,
		at, eventType, rotationID, message)
	if err != nil {
		return fmt.Errorf("insert audit event: %w", err)
	}
	return nil
}

func scanTime(value string) time.Time {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}
	}
	return parsed
}

func scanNullableTime(value sql.NullString) *time.Time {
	if !value.Valid {
		return nil
	}
	parsed := scanTime(value.String)
	return &parsed
}

func timeText(value time.Time) string {
	return value.UTC().Format(time.RFC3339Nano)
}

func nullableTimeText(value *time.Time) any {
	if value == nil {
		return nil
	}
	return timeText(*value)
}

func encodeStrings(values []string) string {
	encoded, _ := json.Marshal(values)
	return string(encoded)
}

func decodeStrings(value string) []string {
	var values []string
	_ = json.Unmarshal([]byte(value), &values)
	return values
}

func placeholders(count int) string {
	if count <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", count), ",")
}

func anyStrings(values []string) []any {
	args := make([]any, len(values))
	for index, value := range values {
		args[index] = value
	}
	return args
}

func (s *Store) listVersions(ctx context.Context) ([]KeyVersion, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, key_id, version, secret_ciphertext, status, created_at, retired_at
		 FROM key_versions ORDER BY version DESC`)
	if err != nil {
		return nil, fmt.Errorf("list key versions: %w", err)
	}
	defer rows.Close()

	versions := make([]KeyVersion, 0)
	for rows.Next() {
		var version KeyVersion
		var ciphertext, createdAt string
		var retiredAt sql.NullString
		if err := rows.Scan(&version.ID, &version.KeyID, &version.Version, &ciphertext,
			&version.Status, &createdAt, &retiredAt); err != nil {
			return nil, fmt.Errorf("scan key version: %w", err)
		}
		secret, err := s.cipher.Decrypt(ciphertext, version.KeyID)
		if err != nil {
			return nil, err
		}
		version.MaskedKey = keyring.MaskSecret(secret)
		version.CreatedAt = scanTime(createdAt)
		version.RetiredAt = scanNullableTime(retiredAt)
		versions = append(versions, version)
	}
	return versions, rows.Err()
}

func (s *Store) listConsumers(ctx context.Context) ([]Consumer, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT c.id, c.name, c.healthy, c.write_key_id, k.version
		 FROM consumers c
		 JOIN key_versions k ON k.key_id = c.write_key_id
		 ORDER BY c.sort_order`)
	if err != nil {
		return nil, fmt.Errorf("list consumers: %w", err)
	}
	defer rows.Close()

	consumers := make([]Consumer, 0)
	byID := make(map[string]int)
	for rows.Next() {
		var consumer Consumer
		var healthy int
		if err := rows.Scan(&consumer.ID, &consumer.Name, &healthy,
			&consumer.WriteKeyID, &consumer.WriteVersion); err != nil {
			return nil, fmt.Errorf("scan consumer: %w", err)
		}
		consumer.Healthy = healthy != 0
		consumer.ReadKeyIDs = []string{}
		consumer.ReadVersions = []int{}
		byID[consumer.ID] = len(consumers)
		consumers = append(consumers, consumer)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	permissions, err := s.db.QueryContext(ctx,
		`SELECT rp.consumer_id, rp.key_id, k.version
		 FROM read_permissions rp
		 JOIN key_versions k ON k.key_id = rp.key_id
		 WHERE rp.revoked_at IS NULL
		 ORDER BY k.version`)
	if err != nil {
		return nil, fmt.Errorf("list read permissions: %w", err)
	}
	defer permissions.Close()
	for permissions.Next() {
		var consumerID, keyID string
		var version int
		if err := permissions.Scan(&consumerID, &keyID, &version); err != nil {
			return nil, fmt.Errorf("scan read permission: %w", err)
		}
		if index, ok := byID[consumerID]; ok {
			consumers[index].ReadKeyIDs = append(consumers[index].ReadKeyIDs, keyID)
			consumers[index].ReadVersions = append(consumers[index].ReadVersions, version)
		}
	}
	return consumers, permissions.Err()
}

func (s *Store) listRotations(ctx context.Context, limit int) ([]Rotation, error) {
	query := `SELECT r.id, r.old_key_id, old.version, r.new_key_id, newer.version,
		        r.status, r.batch_size, r.observe_seconds, r.total_batches,
		        r.completed_batches, r.failed_batch, r.observe_until, r.error,
		        r.created_at, r.updated_at, r.completed_at
		 FROM rotations r
		 JOIN key_versions old ON old.key_id = r.old_key_id
		 JOIN key_versions newer ON newer.key_id = r.new_key_id
		 ORDER BY r.created_at DESC`
	args := []any{}
	if limit > 0 {
		query += " LIMIT ?"
		args = append(args, limit)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list rotations: %w", err)
	}
	defer rows.Close()

	rotations := make([]Rotation, 0)
	byID := make(map[string]int)
	for rows.Next() {
		var rotation Rotation
		var failedBatch sql.NullInt64
		var observeUntil, completedAt sql.NullString
		var createdAt, updatedAt string
		if err := rows.Scan(&rotation.ID, &rotation.OldKeyID, &rotation.OldVersion,
			&rotation.NewKeyID, &rotation.NewVersion, &rotation.Status,
			&rotation.BatchSize, &rotation.ObserveSeconds, &rotation.TotalBatches,
			&rotation.CompletedBatches, &failedBatch, &observeUntil, &rotation.Error,
			&createdAt, &updatedAt, &completedAt); err != nil {
			return nil, fmt.Errorf("scan rotation: %w", err)
		}
		if failedBatch.Valid {
			value := int(failedBatch.Int64)
			rotation.FailedBatch = &value
		}
		rotation.ObserveUntil = scanNullableTime(observeUntil)
		rotation.CompletedAt = scanNullableTime(completedAt)
		rotation.CreatedAt = scanTime(createdAt)
		rotation.UpdatedAt = scanTime(updatedAt)
		rotation.Batches = []RotationBatch{}
		byID[rotation.ID] = len(rotations)
		rotations = append(rotations, rotation)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	batches, err := s.db.QueryContext(ctx,
		`SELECT rotation_id, batch_no, consumer_ids, status, started_at, finished_at, error
		 FROM rotation_batches ORDER BY rotation_id, batch_no`)
	if err != nil {
		return nil, fmt.Errorf("list rotation batches: %w", err)
	}
	defer batches.Close()
	for batches.Next() {
		var rotationID, consumerIDs, status, batchError string
		var startedAt, finishedAt sql.NullString
		var batch RotationBatch
		if err := batches.Scan(&rotationID, &batch.BatchNo, &consumerIDs, &status,
			&startedAt, &finishedAt, &batchError); err != nil {
			return nil, fmt.Errorf("scan rotation batch: %w", err)
		}
		if index, ok := byID[rotationID]; ok {
			batch.ConsumerIDs = decodeStrings(consumerIDs)
			batch.Status = status
			batch.StartedAt = scanNullableTime(startedAt)
			batch.FinishedAt = scanNullableTime(finishedAt)
			batch.Error = batchError
			rotations[index].Batches = append(rotations[index].Batches, batch)
		}
	}
	return rotations, batches.Err()
}

func (s *Store) listAudit(ctx context.Context) ([]AuditEvent, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, at, type, rotation_id, message
		 FROM audit_events ORDER BY id DESC LIMIT 100`)
	if err != nil {
		return nil, fmt.Errorf("list audit events: %w", err)
	}
	defer rows.Close()

	events := make([]AuditEvent, 0)
	for rows.Next() {
		var event AuditEvent
		var at string
		if err := rows.Scan(&event.ID, &at, &event.Type, &event.RotationID,
			&event.Message); err != nil {
			return nil, fmt.Errorf("scan audit event: %w", err)
		}
		event.At = scanTime(at)
		events = append(events, event)
	}
	return events, rows.Err()
}
