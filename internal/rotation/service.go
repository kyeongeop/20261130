package rotation

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"keyrotationconsole/internal/keyring"
)

type Service struct {
	store *Store
	mu    sync.Mutex
	now   func() time.Time
}

func NewService(store *Store) *Service {
	return &Service{store: store, now: time.Now}
}

func (s *Service) State(ctx context.Context) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.finalizeDueLocked(ctx); err != nil {
		return State{}, err
	}
	return s.snapshotLocked(ctx)
}

func (s *Service) snapshotLocked(ctx context.Context) (State, error) {
	versions, err := s.store.listVersions(ctx)
	if err != nil {
		return State{}, err
	}
	consumers, err := s.store.listConsumers(ctx)
	if err != nil {
		return State{}, err
	}
	rotations, err := s.store.listRotations(ctx, 20)
	if err != nil {
		return State{}, err
	}
	audit, err := s.store.listAudit(ctx)
	if err != nil {
		return State{}, err
	}
	return State{
		ServerTime: s.now().UTC(),
		Versions:   versions,
		Consumers:  consumers,
		Rotations:  rotations,
		Audit:      audit,
	}, nil
}

func (s *Service) StartRotation(ctx context.Context, options StartOptions) (Rotation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.finalizeDueLocked(ctx); err != nil {
		return Rotation{}, err
	}
	if options.BatchSize <= 0 || options.BatchSize > 1000 {
		return Rotation{}, fmt.Errorf("batch size must be between 1 and 1000")
	}
	if options.ObserveSeconds < 0 || options.ObserveSeconds > 86400 {
		return Rotation{}, fmt.Errorf("observation window must be between 0 and 86400 seconds")
	}

	var active int
	if err := s.store.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM rotations WHERE status IN (?, ?, ?)`,
		RotationSwitching, RotationObserving, RotationFailed).Scan(&active); err != nil {
		return Rotation{}, fmt.Errorf("check active rotations: %w", err)
	}
	if active > 0 {
		return Rotation{}, ErrRotationInProgress
	}

	consumers, err := s.store.listConsumers(ctx)
	if err != nil {
		return Rotation{}, err
	}
	if len(consumers) == 0 {
		return Rotation{}, errors.New("no consumers are configured")
	}
	oldKeyID := consumers[0].WriteKeyID
	for _, consumer := range consumers[1:] {
		if consumer.WriteKeyID != oldKeyID {
			return Rotation{}, ErrWritersSplit
		}
	}
	if options.BatchSize > len(consumers) {
		options.BatchSize = len(consumers)
	}

	var oldVersion int
	if err := s.store.db.QueryRowContext(ctx,
		`SELECT version FROM key_versions WHERE key_id = ?`, oldKeyID).Scan(&oldVersion); err != nil {
		return Rotation{}, fmt.Errorf("load current key version: %w", err)
	}
	var nextVersion int
	if err := s.store.db.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(version), 0) + 1 FROM key_versions`).Scan(&nextVersion); err != nil {
		return Rotation{}, fmt.Errorf("choose next version: %w", err)
	}
	rotationID, err := keyring.GenerateID("rot_")
	if err != nil {
		return Rotation{}, err
	}
	newKeyID, err := keyring.GenerateID("kv_")
	if err != nil {
		return Rotation{}, err
	}
	secret, err := keyring.GenerateSecret()
	if err != nil {
		return Rotation{}, err
	}
	ciphertext, err := s.store.cipher.Encrypt(secret, newKeyID)
	if err != nil {
		return Rotation{}, err
	}

	now := s.now().UTC()
	totalBatches := (len(consumers) + options.BatchSize - 1) / options.BatchSize
	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return Rotation{}, fmt.Errorf("begin rotation: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO key_versions (key_id, version, secret_ciphertext, status, created_at)
		 VALUES (?, ?, ?, ?, ?)`, newKeyID, nextVersion, ciphertext,
		VersionPublished, timeText(now)); err != nil {
		return Rotation{}, fmt.Errorf("publish new version: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO rotations (
			id, old_key_id, new_key_id, status, batch_size, observe_seconds,
			total_batches, completed_batches, created_at, updated_at
		 ) VALUES (?, ?, ?, ?, ?, ?, ?, 0, ?, ?)`,
		rotationID, oldKeyID, newKeyID, RotationSwitching, options.BatchSize,
		options.ObserveSeconds, totalBatches, timeText(now), timeText(now)); err != nil {
		return Rotation{}, fmt.Errorf("create rotation: %w", err)
	}

	for batchNo := 1; batchNo <= totalBatches; batchNo++ {
		start := (batchNo - 1) * options.BatchSize
		end := min(start+options.BatchSize, len(consumers))
		batchConsumers := consumers[start:end]
		ids := make([]string, 0, len(batchConsumers))
		for _, consumer := range batchConsumers {
			ids = append(ids, consumer.ID)
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO read_permissions (consumer_id, key_id, granted_at)
				 VALUES (?, ?, ?)`, consumer.ID, newKeyID, timeText(now)); err != nil {
				return Rotation{}, fmt.Errorf("grant new key to consumer: %w", err)
			}
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO rotation_batches (rotation_id, batch_no, consumer_ids, status)
			 VALUES (?, ?, ?, ?)`, rotationID, batchNo, encodeStrings(ids), BatchPending); err != nil {
			return Rotation{}, fmt.Errorf("create rotation batch: %w", err)
		}
	}
	if err := insertAudit(ctx, tx, timeText(now), "version.published", rotationID,
		fmt.Sprintf("已生成 v%d 并向全部消费者授予读取权限", nextVersion)); err != nil {
		return Rotation{}, err
	}
	if err := insertAudit(ctx, tx, timeText(now), "rotation.started", rotationID,
		fmt.Sprintf("开始从 v%d 滚动到 v%d，共 %d 批", oldVersion, nextVersion, totalBatches)); err != nil {
		return Rotation{}, err
	}
	if err := tx.Commit(); err != nil {
		return Rotation{}, fmt.Errorf("commit rotation start: %w", err)
	}

	if err := s.executeBatches(ctx, rotationID, 1, options.ObserveSeconds); err != nil {
		return Rotation{}, err
	}
	if err := s.finalizeDueLocked(ctx); err != nil {
		return Rotation{}, err
	}
	return s.rotationByID(ctx, rotationID)
}

func (s *Service) executeBatches(ctx context.Context, rotationID string, startBatch, observeSeconds int) error {
	var totalBatches int
	var newKeyID string
	if err := s.store.db.QueryRowContext(ctx,
		`SELECT total_batches, new_key_id FROM rotations WHERE id = ?`,
		rotationID).Scan(&totalBatches, &newKeyID); err != nil {
		return fmt.Errorf("load rotation progress: %w", err)
	}

	for batchNo := startBatch; batchNo <= totalBatches; batchNo++ {
		if err := s.switchBatch(ctx, rotationID, batchNo, newKeyID); err != nil {
			message := fmt.Sprintf("批次执行异常：%v", err)
			if markErr := s.markBatchFailed(ctx, rotationID, batchNo, s.now().UTC(), message); markErr != nil {
				return fmt.Errorf("%s; preserve failure state: %w", message, markErr)
			}
			return nil
		}

		var status string
		if err := s.store.db.QueryRowContext(ctx,
			`SELECT status FROM rotations WHERE id = ?`, rotationID).Scan(&status); err != nil {
			return fmt.Errorf("read rotation status: %w", err)
		}
		if status == RotationFailed {
			return nil
		}
	}
	return s.startObservation(ctx, rotationID, newKeyID, observeSeconds)
}

func (s *Service) switchBatch(ctx context.Context, rotationID string, batchNo int, newKeyID string) error {
	startedAt := s.now().UTC()
	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin batch %d: %w", batchNo, err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`UPDATE rotation_batches SET status = ?, started_at = ?, finished_at = NULL, error = ''
		 WHERE rotation_id = ? AND batch_no = ?`,
		BatchPending, timeText(startedAt), rotationID, batchNo); err != nil {
		return fmt.Errorf("start batch %d: %w", batchNo, err)
	}

	var consumerIDsJSON string
	if err := tx.QueryRowContext(ctx,
		`SELECT consumer_ids FROM rotation_batches WHERE rotation_id = ? AND batch_no = ?`,
		rotationID, batchNo).Scan(&consumerIDsJSON); err != nil {
		return fmt.Errorf("load batch %d: %w", batchNo, err)
	}
	ids := decodeStrings(consumerIDsJSON)
	if len(ids) == 0 {
		return fmt.Errorf("batch %d has no consumers", batchNo)
	}

	rows, err := tx.QueryContext(ctx,
		`SELECT id, name, healthy FROM consumers WHERE id IN (`+placeholders(len(ids))+`)
		 ORDER BY sort_order`, anyStrings(ids)...)
	if err != nil {
		return fmt.Errorf("check batch %d health: %w", batchNo, err)
	}
	var unhealthy []string
	var found int
	for rows.Next() {
		var id, name string
		var healthy int
		if err := rows.Scan(&id, &name, &healthy); err != nil {
			rows.Close()
			return fmt.Errorf("scan batch %d consumer: %w", batchNo, err)
		}
		found++
		if healthy == 0 {
			unhealthy = append(unhealthy, name)
		}
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close batch %d health rows: %w", batchNo, err)
	}
	if found != len(ids) {
		return fmt.Errorf("batch %d references %d missing consumers", batchNo, len(ids)-found)
	}
	if len(unhealthy) > 0 {
		_ = tx.Rollback()
		return s.markBatchFailed(ctx, rotationID, batchNo, startedAt,
			fmt.Sprintf("消费者写入检查失败：%s", strings.Join(unhealthy, "、")))
	}

	result, err := tx.ExecContext(ctx,
		`UPDATE consumers SET write_key_id = ? WHERE id IN (`+placeholders(len(ids))+`) AND healthy = 1`,
		append([]any{newKeyID}, anyStrings(ids)...)...)
	if err != nil {
		return fmt.Errorf("switch batch %d writers: %w", batchNo, err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("count batch %d writer switches: %w", batchNo, err)
	}
	if changed != int64(len(ids)) {
		_ = tx.Rollback()
		return s.markBatchFailed(ctx, rotationID, batchNo, startedAt,
			"写入端在批次执行期间发生健康状态变化")
	}

	finishedAt := s.now().UTC()
	if _, err := tx.ExecContext(ctx,
		`UPDATE rotation_batches
		 SET status = ?, finished_at = ?, error = ''
		 WHERE rotation_id = ? AND batch_no = ?`,
		BatchSucceeded, timeText(finishedAt), rotationID, batchNo); err != nil {
		return fmt.Errorf("complete batch %d: %w", batchNo, err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE rotations SET completed_batches = ?, updated_at = ?
		 WHERE id = ?`, batchNo, timeText(finishedAt), rotationID); err != nil {
		return fmt.Errorf("advance rotation after batch %d: %w", batchNo, err)
	}
	if err := insertAudit(ctx, tx, timeText(finishedAt), "batch.succeeded", rotationID,
		fmt.Sprintf("第 %d 批写入端切换成功（%d 个消费者）", batchNo, len(ids))); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit batch %d: %w", batchNo, err)
	}
	return nil
}

func (s *Service) markBatchFailed(
	ctx context.Context,
	rotationID string,
	batchNo int,
	startedAt time.Time,
	message string,
) error {
	failedAt := s.now().UTC()
	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin failed batch state: %w", err)
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx,
		`UPDATE rotation_batches
		 SET status = ?, started_at = ?, finished_at = ?, error = ?
		 WHERE rotation_id = ? AND batch_no = ?`,
		BatchFailed, timeText(startedAt), timeText(failedAt), message,
		rotationID, batchNo); err != nil {
		return fmt.Errorf("mark batch %d failed: %w", batchNo, err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE rotations
		 SET status = ?, failed_batch = ?, error = ?, updated_at = ?
		 WHERE id = ?`,
		RotationFailed, batchNo, message, timeText(failedAt), rotationID); err != nil {
		return fmt.Errorf("mark rotation failed: %w", err)
	}
	if err := insertAudit(ctx, tx, timeText(failedAt), "batch.failed", rotationID,
		fmt.Sprintf("第 %d 批失败，滚动已停止：%s", batchNo, message)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit failed batch state: %w", err)
	}
	return nil
}

func (s *Service) startObservation(
	ctx context.Context,
	rotationID, newKeyID string,
	observeSeconds int,
) error {
	now := s.now().UTC()
	observeUntil := now.Add(time.Duration(observeSeconds) * time.Second)
	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin observation: %w", err)
	}
	defer tx.Rollback()

	result, err := tx.ExecContext(ctx,
		`UPDATE rotations SET status = ?, observe_until = ?, updated_at = ?
		 WHERE id = ? AND status = ?`,
		RotationObserving, timeText(observeUntil), timeText(now),
		rotationID, RotationSwitching)
	if err != nil {
		return fmt.Errorf("start observation: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("count observation transition: %w", err)
	}
	if changed != 1 {
		return errors.New("rotation is no longer switching")
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE key_versions SET status = ? WHERE key_id = ?`,
		VersionActive, newKeyID); err != nil {
		return fmt.Errorf("activate new version: %w", err)
	}
	if err := insertAudit(ctx, tx, timeText(now), "observation.started", rotationID,
		fmt.Sprintf("全部批次完成，进入 %d 秒观察窗口", observeSeconds)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit observation: %w", err)
	}
	return nil
}

func (s *Service) FinalizeDue(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.finalizeDueLocked(ctx)
}

// RecoverInterrupted continues a rotation that was cut off by a process restart.
// Committed batches remain intact; unfinished and later batches are evaluated again.
func (s *Service) RecoverInterrupted(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var rotationID string
	var completedBatches, observeSeconds int
	err := s.store.db.QueryRowContext(ctx,
		`SELECT id, completed_batches, observe_seconds FROM rotations
		 WHERE status = ? ORDER BY created_at DESC LIMIT 1`,
		RotationSwitching).Scan(&rotationID, &completedBatches, &observeSeconds)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find interrupted rotation: %w", err)
	}
	if err := s.executeBatches(ctx, rotationID, completedBatches+1, observeSeconds); err != nil {
		return err
	}
	return s.finalizeDueLocked(ctx)
}

func (s *Service) finalizeDueLocked(ctx context.Context) error {
	var rotationID, observeUntilText string
	err := s.store.db.QueryRowContext(ctx,
		`SELECT id, observe_until FROM rotations
		 WHERE status = ? AND observe_until IS NOT NULL
		 ORDER BY created_at DESC LIMIT 1`,
		RotationObserving).Scan(&rotationID, &observeUntilText)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find due rotation: %w", err)
	}
	observeUntil := scanTime(observeUntilText)
	if s.now().UTC().Before(observeUntil) {
		return nil
	}
	return s.completeRotationLocked(ctx, rotationID)
}

func (s *Service) FinalizeRotation(ctx context.Context, rotationID string) (Rotation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.completeRotationLocked(ctx, rotationID); err != nil {
		return Rotation{}, err
	}
	return s.rotationByID(ctx, rotationID)
}

func (s *Service) completeRotationLocked(ctx context.Context, rotationID string) error {
	now := s.now().UTC()
	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin retirement: %w", err)
	}
	defer tx.Rollback()

	var status, oldKeyID, newKeyID string
	var observeUntilValue sql.NullString
	err = tx.QueryRowContext(ctx,
		`SELECT status, old_key_id, new_key_id, observe_until
		 FROM rotations WHERE id = ?`, rotationID).
		Scan(&status, &oldKeyID, &newKeyID, &observeUntilValue)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrRotationNotFound
	}
	if err != nil {
		return fmt.Errorf("load rotation for retirement: %w", err)
	}
	if status != RotationObserving {
		return ErrRotationNotObservable
	}
	if !observeUntilValue.Valid {
		return ErrObservationNotElapsed
	}
	observeUntil := scanTime(observeUntilValue.String)
	if now.Before(observeUntil) {
		return ErrObservationNotElapsed
	}

	var staleWriters int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM consumers WHERE write_key_id <> ?`, newKeyID).
		Scan(&staleWriters); err != nil {
		return fmt.Errorf("verify writer convergence: %w", err)
	}
	if staleWriters > 0 {
		return fmt.Errorf("cannot retire old version: %d consumers still write with it", staleWriters)
	}

	var oldVersion, newVersion int
	if err := tx.QueryRowContext(ctx,
		`SELECT version FROM key_versions WHERE key_id = ?`, oldKeyID).Scan(&oldVersion); err != nil {
		return fmt.Errorf("load old version: %w", err)
	}
	if err := tx.QueryRowContext(ctx,
		`SELECT version FROM key_versions WHERE key_id = ?`, newKeyID).Scan(&newVersion); err != nil {
		return fmt.Errorf("load new version: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE key_versions SET status = ?, retired_at = ? WHERE key_id = ?`,
		VersionRetired, timeText(now), oldKeyID); err != nil {
		return fmt.Errorf("retire old version: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE key_versions SET status = ? WHERE key_id = ?`,
		VersionActive, newKeyID); err != nil {
		return fmt.Errorf("activate new version: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE read_permissions SET revoked_at = ?
		 WHERE key_id = ? AND revoked_at IS NULL`,
		timeText(now), oldKeyID); err != nil {
		return fmt.Errorf("revoke old key reads: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE rotations SET status = ?, completed_at = ?, updated_at = ?
		 WHERE id = ?`, RotationCompleted, timeText(now), timeText(now), rotationID); err != nil {
		return fmt.Errorf("complete rotation: %w", err)
	}
	if err := insertAudit(ctx, tx, timeText(now), "version.retired", rotationID,
		fmt.Sprintf("观察窗口结束，v%d 已停用，消费者仅保留 v%d 读取权限",
			oldVersion, newVersion)); err != nil {
		return err
	}
	if err := insertAudit(ctx, tx, timeText(now), "rotation.completed", rotationID,
		fmt.Sprintf("滚动轮换 v%d → v%d 已完成", oldVersion, newVersion)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit retirement: %w", err)
	}
	return nil
}

func (s *Service) ResumeRotation(ctx context.Context, rotationID string) (Rotation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.finalizeDueLocked(ctx); err != nil {
		return Rotation{}, err
	}
	var status, errorText string
	var observeSeconds int
	var failedBatch sql.NullInt64
	err := s.store.db.QueryRowContext(ctx,
		`SELECT status, observe_seconds, failed_batch, error
		 FROM rotations WHERE id = ?`, rotationID).
		Scan(&status, &observeSeconds, &failedBatch, &errorText)
	if errors.Is(err, sql.ErrNoRows) {
		return Rotation{}, ErrRotationNotFound
	}
	if err != nil {
		return Rotation{}, fmt.Errorf("load failed rotation: %w", err)
	}
	if status != RotationFailed || !failedBatch.Valid {
		return Rotation{}, ErrRotationNotFailed
	}

	var consumerIDsText string
	if err := s.store.db.QueryRowContext(ctx,
		`SELECT consumer_ids FROM rotation_batches
		 WHERE rotation_id = ? AND batch_no = ?`,
		rotationID, failedBatch.Int64).Scan(&consumerIDsText); err != nil {
		return Rotation{}, fmt.Errorf("load failed batch: %w", err)
	}
	ids := decodeStrings(consumerIDsText)
	rows, err := s.store.db.QueryContext(ctx,
		`SELECT name FROM consumers WHERE healthy = 0 AND id IN (`+
			placeholders(len(ids))+`) ORDER BY sort_order`, anyStrings(ids)...)
	if err != nil {
		return Rotation{}, fmt.Errorf("check recovered consumers: %w", err)
	}
	var unhealthy []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return Rotation{}, fmt.Errorf("scan recovered consumer: %w", err)
		}
		unhealthy = append(unhealthy, name)
	}
	if err := rows.Close(); err != nil {
		return Rotation{}, err
	}
	if len(unhealthy) > 0 {
		return Rotation{}, fmt.Errorf("%w: %s", ErrFailedBatchUnhealthy,
			strings.Join(unhealthy, "、"))
	}

	now := s.now().UTC()
	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return Rotation{}, fmt.Errorf("begin resume: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx,
		`UPDATE rotation_batches
		 SET status = ?, started_at = NULL, finished_at = NULL, error = ''
		 WHERE rotation_id = ? AND batch_no = ?`,
		BatchPending, rotationID, failedBatch.Int64); err != nil {
		return Rotation{}, fmt.Errorf("reset failed batch: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE rotations
		 SET status = ?, failed_batch = NULL, error = '', updated_at = ?
		 WHERE id = ?`, RotationSwitching, timeText(now), rotationID); err != nil {
		return Rotation{}, fmt.Errorf("resume rotation: %w", err)
	}
	if err := insertAudit(ctx, tx, timeText(now), "rotation.resumed", rotationID,
		fmt.Sprintf("消费者已恢复，从第 %d 批显式恢复滚动", failedBatch.Int64)); err != nil {
		return Rotation{}, err
	}
	if err := tx.Commit(); err != nil {
		return Rotation{}, fmt.Errorf("commit resume: %w", err)
	}
	if err := s.executeBatches(ctx, rotationID, int(failedBatch.Int64), observeSeconds); err != nil {
		return Rotation{}, err
	}
	if err := s.finalizeDueLocked(ctx); err != nil {
		return Rotation{}, err
	}
	return s.rotationByID(ctx, rotationID)
}

func (s *Service) rotationByID(ctx context.Context, rotationID string) (Rotation, error) {
	rotations, err := s.store.listRotations(ctx, 0)
	if err != nil {
		return Rotation{}, err
	}
	for _, rotation := range rotations {
		if rotation.ID == rotationID {
			return rotation, nil
		}
	}
	return Rotation{}, ErrRotationNotFound
}

func (s *Service) SetConsumerHealth(ctx context.Context, consumerID string, healthy bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var name string
	err := s.store.db.QueryRowContext(ctx,
		`SELECT name FROM consumers WHERE id = ?`, consumerID).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrConsumerNotFound
	}
	if err != nil {
		return fmt.Errorf("load consumer: %w", err)
	}
	now := s.now().UTC()
	tx, err := s.store.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin health update: %w", err)
	}
	defer tx.Rollback()
	value := 0
	stateText := "故障"
	eventType := "consumer.unhealthy"
	if healthy {
		value = 1
		stateText = "健康"
		eventType = "consumer.healthy"
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE consumers SET healthy = ? WHERE id = ?`, value, consumerID); err != nil {
		return fmt.Errorf("update consumer health: %w", err)
	}
	if err := insertAudit(ctx, tx, timeText(now), eventType, "",
		fmt.Sprintf("%s 已标记为%s", name, stateText)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit consumer health: %w", err)
	}
	return nil
}

func (s *Service) ConsumerKeyring(ctx context.Context, consumerID string) (ConsumerKeyring, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var result ConsumerKeyring
	err := s.store.db.QueryRowContext(ctx,
		`SELECT c.write_key_id, k.version
		 FROM consumers c
		 JOIN key_versions k ON k.key_id = c.write_key_id
		 WHERE c.id = ?`, consumerID).
		Scan(&result.WriteKeyID, &result.WriteVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return ConsumerKeyring{}, ErrConsumerNotFound
	}
	if err != nil {
		return ConsumerKeyring{}, fmt.Errorf("load consumer keyring: %w", err)
	}
	result.ConsumerID = consumerID
	result.Readable = []ReadableKey{}

	rows, err := s.store.db.QueryContext(ctx,
		`SELECT k.key_id, k.version, k.status, k.secret_ciphertext
		 FROM read_permissions rp
		 JOIN key_versions k ON k.key_id = rp.key_id
		 WHERE rp.consumer_id = ? AND rp.revoked_at IS NULL
		 ORDER BY k.version`, consumerID)
	if err != nil {
		return ConsumerKeyring{}, fmt.Errorf("list consumer keyring: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var item ReadableKey
		var ciphertext string
		if err := rows.Scan(&item.KeyID, &item.Version, &item.Status, &ciphertext); err != nil {
			return ConsumerKeyring{}, fmt.Errorf("scan consumer keyring: %w", err)
		}
		secret, err := s.store.cipher.Decrypt(ciphertext, item.KeyID)
		if err != nil {
			return ConsumerKeyring{}, err
		}
		item.Key = secret
		result.Readable = append(result.Readable, item)
	}
	return result, rows.Err()
}
