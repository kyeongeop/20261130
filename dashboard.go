package rotation

import "time"

type KeySummary struct {
	ID          string     `json:"id,omitempty"`
	Version     int64      `json:"version,omitempty"`
	Fingerprint string     `json:"fingerprint,omitempty"`
	CreatedAt   *time.Time `json:"created_at,omitempty"`
	Status      KeyStatus  `json:"status,omitempty"`
}

type PlanSummary struct {
	ID        string     `json:"id"`
	LineageID string     `json:"lineage_id"`
	Version   int64      `json:"version"`
	Name      string     `json:"name"`
	CreatedAt *time.Time `json:"created_at,omitempty"`
}

type EnvironmentStatus struct {
	ID                  string      `json:"id"`
	Name                string      `json:"name"`
	Paused              bool        `json:"paused"`
	Plan                PlanSummary `json:"plan"`
	Key                 KeySummary  `json:"key"`
	SyncStatus          SyncStatus  `json:"sync_status"`
	SyncSource          string      `json:"sync_source,omitempty"`
	LastSyncAt          *time.Time  `json:"last_sync_at,omitempty"`
	OutOfSyncSince      *time.Time  `json:"out_of_sync_since,omitempty"`
	OutOfSyncForSeconds *int64      `json:"out_of_sync_for_seconds,omitempty"`
	PlanVersionLag      int64       `json:"plan_version_lag"`
	UpdatedAt           time.Time   `json:"updated_at"`
}

type Dashboard struct {
	GeneratedAt           time.Time           `json:"generated_at"`
	Environments          []EnvironmentStatus `json:"environments"`
	OutOfSyncEnvironments []string            `json:"out_of_sync_environments"`
	RecentEvents          []AuditEvent        `json:"recent_events"`
}

type CopyPlanRequest struct {
	SourceEnvironment string `json:"source_environment"`
	TargetEnvironment string `json:"target_environment"`
}

type CopyPlanResult struct {
	SourcePlanID string `json:"source_plan_id"`
	TargetPlanID string `json:"target_plan_id"`
	PlanVersion  int64  `json:"plan_version"`
	KeyCopied    bool   `json:"key_copied"`
}

type SyncRequest struct {
	SourceEnvironment  string   `json:"source_environment"`
	TargetEnvironments []string `json:"target_environments"`
}

type TargetSyncResult struct {
	Environment    string     `json:"environment"`
	PlanID         string     `json:"plan_id,omitempty"`
	PlanVersion    int64      `json:"plan_version,omitempty"`
	KeyCopied      bool       `json:"key_copied"`
	SyncStatus     SyncStatus `json:"sync_status"`
	OutOfSyncSince *time.Time `json:"out_of_sync_since,omitempty"`
	Error          string     `json:"error,omitempty"`
}

type MultiEnvironmentSyncResult struct {
	SourceEnvironment string             `json:"source_environment"`
	StartedAt         time.Time          `json:"started_at"`
	CompletedAt       time.Time          `json:"completed_at"`
	Targets           []TargetSyncResult `json:"targets"`
}

type RollbackResult struct {
	Environment    string      `json:"environment"`
	Plan           PlanSummary `json:"plan"`
	Key            KeySummary  `json:"key"`
	SyncStatus     SyncStatus  `json:"sync_status"`
	OutOfSyncSince *time.Time  `json:"out_of_sync_since,omitempty"`
}
