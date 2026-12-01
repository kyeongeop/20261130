package rotation

import "context"

// Store keeps plans, environment snapshots, key metadata, and the audit trail.
// Implementations may be process-local (MemoryStore) or database-backed.
type Store interface {
	SaveEnvironment(context.Context, Environment) error
	GetEnvironment(context.Context, string) (Environment, error)
	ListEnvironments(context.Context) ([]Environment, error)
	SavePlan(context.Context, Plan) error
	GetPlan(context.Context, string) (Plan, error)
	SaveKeyVersion(context.Context, KeyVersion) error
	GetKeyVersion(context.Context, string) (KeyVersion, error)
	ListKeyVersions(context.Context, string) ([]KeyVersion, error)
	AppendEvent(context.Context, AuditEvent) error
	ListEvents(context.Context, int) ([]AuditEvent, error)
}

var (
	_ Store = (*MemoryStore)(nil)
	_ Store = (*SQLStore)(nil)
)
