package rotation

import "time"

// Step identifies one stage of a rehearsal.
type Step string

const (
	StepPrepare  Step = "prepare"
	StepRead     Step = "read"
	StepWrite    Step = "write"
	StepDerive   Step = "derive"
	StepRollback Step = "rollback"
	StepCleanup  Step = "cleanup"
)

// StepStatus is the outcome of one rehearsal stage.
type StepStatus string

const (
	StatusPassed  StepStatus = "passed"
	StatusFailed  StepStatus = "failed"
	StatusSkipped StepStatus = "skipped"
)

// ServiceConfig describes the service configuration copied into a rehearsal
// namespace. It intentionally contains references and metadata, not secret
// material.
type ServiceConfig struct {
	ServiceID  string            `json:"service_id"`
	Namespace  string            `json:"namespace"`
	ConfigName string            `json:"config_name"`
	SecretName string            `json:"secret_name"`
	KeyName    string            `json:"key_name"`
	Version    int               `json:"version"`
	Labels     map[string]string `json:"labels,omitempty"`
}

// RehearsalRequest is the JSON input accepted by the command-line console.
type RehearsalRequest struct {
	Config      ServiceConfig `json:"config"`
	Permissions []string      `json:"permissions"`
}

// MissingPermission names a permission that blocked a stage.
type MissingPermission struct {
	Step       Step   `json:"step"`
	Permission string `json:"permission"`
	Resource   string `json:"resource"`
}

// Failure records the precise stage and resource that failed.
type Failure struct {
	Step       Step   `json:"step"`
	Location   string `json:"location"`
	Resource   string `json:"resource"`
	Permission string `json:"permission,omitempty"`
	Message    string `json:"message"`
}

// StepResult is the observable outcome of one stage.
type StepResult struct {
	Step       Step       `json:"step"`
	Status     StepStatus `json:"status"`
	Permission string     `json:"permission,omitempty"`
	Location   string     `json:"location"`
	Message    string     `json:"message,omitempty"`
	DurationMS int64      `json:"duration_ms"`
}

// RehearsalReport is safe to log: it never contains secret values.
type RehearsalReport struct {
	Mode                       string              `json:"mode"`
	RehearsalID                string              `json:"rehearsal_id"`
	Status                     StepStatus          `json:"status"`
	SourceNamespace            string              `json:"source_namespace"`
	TemporaryNamespace         string              `json:"temporary_namespace"`
	Steps                      []StepResult        `json:"steps"`
	MissingPermissions         []MissingPermission `json:"missing_permissions"`
	Failures                   []Failure           `json:"failures"`
	FailedStep                 Step                `json:"failed_step,omitempty"`
	FailureLocation            string              `json:"failure_location,omitempty"`
	ProductionSecretsUnchanged bool                `json:"production_secrets_unchanged"`
	ProductionAuditUnchanged   bool                `json:"production_audit_unchanged"`
	StartedAt                  time.Time           `json:"started_at"`
	FinishedAt                 time.Time           `json:"finished_at"`
}
