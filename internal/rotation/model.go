// Package rotation implements the key rotation console state machine,
// including staged rollforward, automatic rollback, and the manual recovery
// workflow used once old key destruction has started.
package rotation

import "errors"

// Stage is a single step in the key rotation lifecycle.
type Stage string

const (
	// StageGenerate creates a brand new key in the key store.
	StageGenerate Stage = "generate_new_key"
	// StageDualWrite makes the service layer accept both old and new keys.
	StageDualWrite Stage = "dual_write"
	// StageRollout switches traffic so the new key is the primary credential.
	StageRollout Stage = "rollout_new_key"
	// StageVerifyAll verifies every known service with the new key.
	StageVerifyAll Stage = "verify_all_services"
	// StageRevokeRead removes read access from the old key version.
	StageRevokeRead Stage = "revoke_old_read"
	// StageDestroyOld irreversibly destroys the old key material.
	StageDestroyOld Stage = "destroy_old_key"
	// StageComplete marks a fully finished rotation.
	StageComplete Stage = "complete"
)

// Stages lists every lifecycle stage in rollforward order.
var Stages = []Stage{
	StageGenerate,
	StageDualWrite,
	StageRollout,
	StageVerifyAll,
	StageRevokeRead,
	StageDestroyOld,
	StageComplete,
}

// irreversibleStage is the first stage from which an automatic rollback is no
// longer safe, because old key material may already be destroyed.
const irreversibleStage = StageDestroyOld

// Status describes the current high-level state of a rotation.
type Status string

const (
	StatusInProgress     Status = "in_progress"
	StatusFailed         Status = "failed"
	StatusRollingBack    Status = "rolling_back"
	StatusRolledBack     Status = "rolled_back"
	StatusManualRecovery Status = "manual_recovery"
	StatusComplete       Status = "complete"
)

// ErrManualRecoveryRequired is returned by Rollback once old key destruction
// has started. The rotation is blocked and must be recovered by a human using
// the manual recovery workflow.
var ErrManualRecoveryRequired = errors.New("rotation: old key destruction has started; automatic rollback is blocked, manual recovery required")

// ErrNoRollback is returned when a rollback is requested for a rotation that
// has nothing to return to.
var ErrNoRollback = errors.New("rotation: rotation has no previous stage to roll back to")

// ErrInvalidTransition is returned for state machine transitions that are not
// allowed from the current status.
var ErrInvalidTransition = errors.New("rotation: invalid state transition")

// CanAutoRollback reports whether an automatic rollback remains possible.
// From the destruction stage onward the old key can no longer be trusted to
// exist, so the console must block instead.
func CanAutoRollback(current Stage) bool {
	for _, s := range Stages {
		if s == irreversibleStage {
			return false
		}
		if s == current {
			return true
		}
	}
	return false
}

// previousStage returns the rollback target: the stage immediately before the
// current one. The initial generate stage rolls back to an empty string,
// meaning the whole rotation is abandoned.
func previousStage(current Stage) Stage {
	for i, s := range Stages {
		if s == current {
			if i == 0 {
				return ""
			}
			return Stages[i-1]
		}
	}
	return ""
}
