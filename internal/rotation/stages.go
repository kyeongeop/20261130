package rotation

import (
	"context"
	"fmt"
)

// Advance moves the rotation one stage forward, running the infrastructure
// operation associated with that stage. When an operation fails before old
// key destruction has begun, the console automatically rolls back to the
// previous stage and restores the old version's read access. From the
// destruction stage onward failures block automatic rollback and open the
// manual recovery flow instead.
func (c *Console) Advance(ctx context.Context, id string) (*Rotation, error) {
	r, err := c.store.GetRotation(ctx, id)
	if err != nil {
		return nil, err
	}
	if r.Status != StatusInProgress {
		return r, fmt.Errorf("%w: rotation %s is %s", ErrInvalidTransition, id, r.Status)
	}
	next, err := nextStage(r.CurrentStage)
	if err != nil {
		return r, err
	}
	r.PreviousStage = r.CurrentStage
	r.CurrentStage = next

	opErr := c.applyStage(ctx, r, next)
	if opErr == nil {
		if err := c.store.SaveRotation(ctx, r); err != nil {
			return r, err
		}
		c.record(ctx, r, "advance", fmt.Sprintf("entered stage %s", next), true)
		if next == StageComplete {
			r.Status = StatusComplete
			if err := c.store.SaveRotation(ctx, r); err != nil {
				return r, err
			}
			c.record(ctx, r, "complete", "rotation completed", true)
		}
		return r, nil
	}

	c.record(ctx, r, "stage_failed", fmt.Sprintf("stage %s failed: %v", next, opErr), false)
	return c.handleFailure(ctx, r, opErr)
}

func nextStage(current Stage) (Stage, error) {
	for i, s := range Stages {
		if s == current {
			if i == len(Stages)-1 {
				return "", fmt.Errorf("%w: rotation already complete", ErrInvalidTransition)
			}
			return Stages[i+1], nil
		}
	}
	return "", fmt.Errorf("%w: unknown stage %q", ErrInvalidTransition, current)
}

// applyStage performs the concrete infrastructure change of entering stage.
func (c *Console) applyStage(ctx context.Context, r *Rotation, stage Stage) error {
	switch stage {
	case StageGenerate:
		// Already performed by Start; kept for explicit state machine use.
		return validateKeyVersion(ctx, c.keys, r.NewVersion)
	case StageDualWrite:
		// Old and new key both readable; the new one is not primary yet.
		if err := c.keys.SetRead(ctx, r.OldVersion, true); err != nil {
			return err
		}
		return c.keys.SetRead(ctx, r.NewVersion, true)
	case StageRollout:
		return c.keys.SetActive(ctx, r.NewVersion)
	case StageVerifyAll:
		return c.verifyServices(ctx, r.NewVersion)
	case StageRevokeRead:
		// Remove read access from the old version while keeping its material
		// for an emergency rollback.
		return c.keys.SetRead(ctx, r.OldVersion, false)
	case StageDestroyOld:
		if err := c.keys.Destroy(ctx, r.OldVersion); err != nil {
			return err
		}
		return nil
	case StageComplete:
		return nil
	default:
		return fmt.Errorf("%w: %q", ErrInvalidTransition, stage)
	}
}

// verifyServices probes every known service and aggregates failures.
func (c *Console) verifyServices(ctx context.Context, keyVersion int) error {
	services := c.services.Services()
	if len(services) == 0 {
		return fmt.Errorf("no known services registered for verification")
	}
	var failed []string
	for _, svc := range services {
		if err := svc.Verify(ctx, keyVersion); err != nil {
			failed = append(failed, fmt.Sprintf("%s: %v", svc.Name(), err))
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("service verification failed for %d/%d services: %v",
			len(failed), len(services), failed)
	}
	return nil
}

// handleFailure chooses between automatic rollback and the blocked manual
// recovery path based on how far the rotation progressed.
func (c *Console) handleFailure(ctx context.Context, r *Rotation, cause error) (*Rotation, error) {
	if CanAutoRollback(r.CurrentStage) {
		rbErr := c.rollback(ctx, r, cause)
		if rbErr != nil {
			r.Status = StatusFailed
			_ = c.store.SaveRotation(ctx, r)
			return r, rbErr
		}
		return r, fmt.Errorf("stage failed and rollback completed: %w", cause)
	}
	return c.blockForManualRecovery(ctx, r, cause)
}

func validateKeyVersion(ctx context.Context, keys KeyStore, version int) error {
	v, err := keys.Get(ctx, version)
	if err != nil {
		return err
	}
	return validateKey(v.Material)
}
