package rotation

import "context"

// KeyStore is the infrastructure boundary around key material lifecycle.
// Implementations must be safe for concurrent use.
type KeyStore interface {
	// Create stores a new key version and returns its version number.
	Create(ctx context.Context, material []byte) (int, error)
	// Get retrieves a single key version.
	Get(ctx context.Context, version int) (*KeyVersion, error)
	// SetActive marks exactly one version as the primary credential.
	SetActive(ctx context.Context, version int) error
	// SetRead toggles read access for a version.
	SetRead(ctx context.Context, version int, open bool) error
	// Destroy irreversibly deletes key material for a version.
	Destroy(ctx context.Context, version int) error
	// List returns all known versions ordered by version number.
	List(ctx context.Context) ([]*KeyVersion, error)
}

// ServiceProbe verifies that one known service can authenticate and read
// with the given key version. A non-nil error means verification failed.
type ServiceProbe interface {
	Name() string
	Verify(ctx context.Context, keyVersion int) error
}

// ServiceRegistry enumerates every known service that must be verified during
// a rotation.
type ServiceRegistry interface {
	Services() []ServiceProbe
}

// Event is a journal entry describing an operation the console attempted.
type Event struct {
	RotationID string
	Stage      Stage
	Action     string
	Detail     string
	Success    bool
}

// EventSink receives journal events, for example to write an audit log.
type EventSink interface {
	Record(ctx context.Context, ev Event)
}
