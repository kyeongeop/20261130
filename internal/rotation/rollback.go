package rotation

import (
	"context"
	"errors"
	"fmt"
)

// Rollback is the explicit "rotation rollback" console operation. It refuses
// to proceed once old key destruction has started and opens the manual
// recovery workflow instead, returning ErrManualRecoveryRequired.
func (c *Console) Rollback(ctx context.Context, id string) (*Rotation, error) {
	r, err := c.store.GetRotation(ctx, id)
	if err != nil {
		return nil, err
	}
	switch r.Status {
	case StatusRolledBack, StatusComplete:
		return r, fmt.Errorf("%w: rotation %s is %s", ErrInvalidTransition, id, r.Status)
	case StatusManualRecovery:
		return r, ErrManualRecoveryRequired
	}
	if !CanAutoRollback(r.CurrentStage) {
		return c.blockForManualRecovery(ctx, r, ErrManualRecoveryRequired)
	}
	if r.PreviousStage == "" && r.CurrentStage == StageGenerate {
		return r, ErrNoRollback
	}
	if err := c.rollback(ctx, r, errors.New("operator requested rollback")); err != nil {
		r.Status = StatusFailed
		_ = c.store.SaveRotation(ctx, r)
		return r, err
	}
	return r, nil
}

// rollback reverses the current stage, returns to the previous stage,
// reopens read access on the old key version and re-verifies every known
// service against the old version before marking the rotation rolled back.
func (c *Console) rollback(ctx context.Context, r *Rotation, cause error) error {
	r.Status = StatusRollingBack
	if err := c.store.SaveRotation(ctx, r); err != nil {
		return err
	}
	c.record(ctx, r, "rollback_begin", fmt.Sprintf("cause: %v", cause), true)

	target := previousStage(r.CurrentStage)
	if err := c.reverseStage(ctx, r, r.CurrentStage); err != nil {
		c.record(ctx, r, "rollback_failed", err.Error(), false)
		return fmt.Errorf("rollback reversal failed: %w", err)
	}

	// The old key must be readable again before any service is re-verified.
	if err := c.keys.SetRead(ctx, r.OldVersion, true); err != nil {
		c.record(ctx, r, "rollback_failed", err.Error(), false)
		return fmt.Errorf("reopen old version read access: %w", err)
	}
	if err := c.keys.SetActive(ctx, r.OldVersion); err != nil {
		c.record(ctx, r, "rollback_failed", err.Error(), false)
		return fmt.Errorf("restore old active version: %w", err)
	}
	if err := c.verifyServices(ctx, r.OldVersion); err != nil {
		c.record(ctx, r, "rollback_verify_failed", err.Error(), false)
		return fmt.Errorf("post-rollback service verification failed: %w", err)
	}

	r.RollbackStage = r.CurrentStage
	r.CurrentStage = target
	r.Status = StatusRolledBack
	if err := c.store.SaveRotation(ctx, r); err != nil {
		return err
	}
	c.record(ctx, r, "rollback_complete",
		fmt.Sprintf("restored stage %s and reopened read on version %d; all services verified", target, r.OldVersion), true)
	return nil
}

// reverseStage undoes the infrastructure effect of the stage being left.
func (c *Console) reverseStage(ctx context.Context, r *Rotation, stage Stage) error {
	switch stage {
	case StageDualWrite:
		// New key is no longer needed for dual writes.
		return c.keys.SetRead(ctx, r.NewVersion, false)
	case StageRollout:
		// New key was promoted; demote it by restoring the old one below.
		return nil
	case StageVerifyAll, StageGenerate:
		// No external mutation happened on these stages.
		return nil
	case StageRevokeRead:
		// Read access on the old key was withdrawn; the generic rollback
		// sequence reopens it and restores it as the active version.
		return nil
	default:
		// Revoke/destroy stages are unreachable here because CanAutoRollback
		// guards the entry point.
		return fmt.Errorf("%w: cannot reverse stage %q automatically", ErrManualRecoveryRequired, stage)
	}
}

// blockForManualRecovery is the safety stop: automatic rollback is blocked,
// the rotation is marked manual_recovery and an operator task is created.
func (c *Console) blockForManualRecovery(ctx context.Context, r *Rotation, cause error) (*Rotation, error) {
	r.Status = StatusManualRecovery
	if err := c.store.SaveRotation(ctx, r); err != nil {
		return r, err
	}
	task := &RecoveryTask{
		RotationID: r.ID,
		OldVersion: r.OldVersion,
		Reason:     fmt.Sprintf("stage %s reached irreversible zone: %v", r.CurrentStage, cause),
	}
	if _, err := c.store.CreateRecoveryTask(ctx, task); err != nil {
		return r, err
	}
	c.record(ctx, r, "manual_recovery_blocked",
		fmt.Sprintf("automatic rollback blocked at stage %s; recovery task %d opened", r.CurrentStage, task.ID), false)
	return r, fmt.Errorf("%w (rotation %s, task %d)", ErrManualRecoveryRequired, r.ID, task.ID)
}

// RecoveryTask exposes the open manual recovery item for operator tooling.
func (c *Console) RecoveryTask(ctx context.Context, id string) (*RecoveryTask, error) {
	return c.store.GetRecoveryTask(ctx, id)
}

// ResolveRecovery is the human-driven close-out after an operator has, for
// example, restored key material from an offline backup. It marks the
// recovery task resolved and records the operator action in the journal.
func (c *Console) ResolveRecovery(ctx context.Context, id string, note string) (*RecoveryTask, error) {
	r, err := c.store.GetRotation(ctx, id)
	if err != nil {
		return nil, err
	}
	if r.Status != StatusManualRecovery {
		return nil, fmt.Errorf("%w: rotation %s is not in manual recovery", ErrInvalidTransition, id)
	}
	task, err := c.store.GetRecoveryTask(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := c.store.ResolveRecoveryTask(ctx, task.ID); err != nil {
		return nil, err
	}
	c.record(ctx, r, "manual_recovery_resolved", note, true)
	return c.store.GetRecoveryTask(ctx, id)
}
