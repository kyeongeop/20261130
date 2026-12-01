package rotation

import "time"

const (
	SyncStatusSynchronized SyncStatus = "synchronized"
	SyncStatusOutOfSync    SyncStatus = "out_of_sync"
	SyncStatusNeverSynced  SyncStatus = "never_synced"
)

const (
	KeyStatusActive  KeyStatus = "active"
	KeyStatusRetired KeyStatus = "retired"
)

const (
	EventPlanActivated      = "plan_activated"
	EventPlanCopied         = "plan_copied"
	EventSyncSucceeded      = "sync_succeeded"
	EventSyncInterrupted    = "sync_interrupted"
	EventEnvironmentPaused  = "environment_paused"
	EventEnvironmentResumed = "environment_resumed"
	EventEnvironmentRolled  = "environment_rolled_back"
	EventKeyRotated         = "key_rotated"
)

type SyncStatus string
type KeyStatus string

// Plan is environment-independent configuration. It deliberately has no key
// material or key references, so a plan can be copied without copying keys.
type Plan struct {
	ID        string            `json:"id"`
	LineageID string            `json:"lineage_id"`
	Version   int64             `json:"version"`
	Name      string            `json:"name"`
	Steps     []PlanStep        `json:"steps"`
	Metadata  map[string]string `json:"metadata,omitempty"`
	CreatedAt time.Time         `json:"created_at"`
}

type PlanStep struct {
	Order        int    `json:"order"`
	Action       string `json:"action"`
	DelaySeconds int    `json:"delay_seconds"`
}

// KeyVersion contains non-secret key metadata only. Fingerprint identifies a
// key version without exposing the key itself.
type KeyVersion struct {
	ID          string     `json:"id"`
	Environment string     `json:"environment"`
	PlanID      string     `json:"plan_id"`
	Version     int64      `json:"version"`
	Fingerprint string     `json:"fingerprint"`
	Status      KeyStatus  `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	RetiredAt   *time.Time `json:"retired_at,omitempty"`
}

// VersionPoint is a complete restorable point for one environment. Rollback
// restores that environment's plan and key independently of other environments.
type VersionPoint struct {
	PlanID      string    `json:"plan_id"`
	PlanVersion int64     `json:"plan_version"`
	KeyID       string    `json:"key_id,omitempty"`
	KeyVersion  int64     `json:"key_version,omitempty"`
	ActivatedAt time.Time `json:"activated_at"`
}

type Environment struct {
	ID                 string         `json:"id"`
	Name               string         `json:"name"`
	CurrentPlanID      string         `json:"current_plan_id"`
	CurrentPlanVersion int64          `json:"current_plan_version"`
	CurrentKeyID       string         `json:"current_key_id,omitempty"`
	CurrentKeyVersion  int64          `json:"current_key_version,omitempty"`
	Paused             bool           `json:"paused"`
	SyncStatus         SyncStatus     `json:"sync_status"`
	SyncSource         string         `json:"sync_source,omitempty"`
	LastSyncAt         *time.Time     `json:"last_sync_at,omitempty"`
	OutOfSyncSince     *time.Time     `json:"out_of_sync_since,omitempty"`
	History            []VersionPoint `json:"history"`
	UpdatedAt          time.Time      `json:"updated_at"`
}

type AuditEvent struct {
	ID          string    `json:"id"`
	At          time.Time `json:"at"`
	Environment string    `json:"environment"`
	Type        string    `json:"type"`
	Message     string    `json:"message"`
}

func (e Environment) currentPoint(at time.Time) VersionPoint {
	return VersionPoint{
		PlanID:      e.CurrentPlanID,
		PlanVersion: e.CurrentPlanVersion,
		KeyID:       e.CurrentKeyID,
		KeyVersion:  e.CurrentKeyVersion,
		ActivatedAt: at,
	}
}

func (e *Environment) appendCurrentPoint(at time.Time) {
	point := e.currentPoint(at)
	if len(e.History) > 0 {
		last := e.History[len(e.History)-1]
		if last.PlanID == point.PlanID && last.KeyID == point.KeyID {
			return
		}
	}
	e.History = append(e.History, point)
}
