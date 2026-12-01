package rotation

import (
	"context"
	"fmt"
	"sort"
	"sync"
)

// MemoryKeyStore is an in-memory KeyStore used by tests and the demo CLI.
type MemoryKeyStore struct {
	mu       sync.Mutex
	versions map[int]*KeyVersion
	next     int
}

// NewMemoryKeyStore returns an empty memory store.
func NewMemoryKeyStore() *MemoryKeyStore {
	return &MemoryKeyStore{versions: map[int]*KeyVersion{}, next: 1}
}

// Seed inserts an initial active, readable key and returns its version.
func (m *MemoryKeyStore) Seed(ctx context.Context) (int, error) {
	material, err := GenerateKey()
	if err != nil {
		return 0, err
	}
	return m.CreateWithState(ctx, material, true, true)
}

// CreateWithState stores a version with explicit flags (test helper).
func (m *MemoryKeyStore) CreateWithState(_ context.Context, material []byte, active, readOpen bool) (int, error) {
	if err := validateKey(material); err != nil {
		return 0, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	version := m.next
	m.next++
	m.versions[version] = &KeyVersion{
		Version:  version,
		Material: append([]byte(nil), material...),
		Active:   active,
		ReadOpen: readOpen,
	}
	return version, nil
}

// Create stores a new inactive but readable key version.
func (m *MemoryKeyStore) Create(_ context.Context, material []byte) (int, error) {
	return m.CreateWithState(context.Background(), material, false, true)
}

// Get returns a copy of one version.
func (m *MemoryKeyStore) Get(_ context.Context, version int) (*KeyVersion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.versions[version]
	if !ok {
		return nil, fmt.Errorf("key version %d not found", version)
	}
	cp := *v
	cp.Material = append([]byte(nil), v.Material...)
	return &cp, nil
}

// SetActive makes version the only active key.
func (m *MemoryKeyStore) SetActive(_ context.Context, version int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.versions[version]; !ok {
		return fmt.Errorf("key version %d not found", version)
	}
	for _, v := range m.versions {
		v.Active = v.Version == version
	}
	return nil
}

// SetRead toggles read access for one version.
func (m *MemoryKeyStore) SetRead(_ context.Context, version int, open bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.versions[version]
	if !ok {
		return fmt.Errorf("key version %d not found", version)
	}
	if v.Destroyed {
		return fmt.Errorf("key version %d is destroyed", version)
	}
	v.ReadOpen = open
	return nil
}

// Destroy permanently removes key material.
func (m *MemoryKeyStore) Destroy(_ context.Context, version int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.versions[version]
	if !ok {
		return fmt.Errorf("key version %d not found", version)
	}
	if v.Destroyed {
		return fmt.Errorf("key version %d already destroyed", version)
	}
	v.Material = nil
	v.Destroyed = true
	v.ReadOpen = false
	v.Active = false
	return nil
}

// List returns versions ordered by number.
func (m *MemoryKeyStore) List(_ context.Context) ([]*KeyVersion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*KeyVersion, 0, len(m.versions))
	for _, v := range m.versions {
		cp := *v
		if v.Material != nil {
			cp.Material = append([]byte(nil), v.Material...)
		}
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, nil
}

// StaticRegistry is a fixed list of service probes.
type StaticRegistry struct {
	probes []ServiceProbe
}

// NewStaticRegistry builds a registry from the given probes.
func NewStaticRegistry(probes ...ServiceProbe) *StaticRegistry {
	return &StaticRegistry{probes: probes}
}

// Services implements ServiceRegistry.
func (r *StaticRegistry) Services() []ServiceProbe {
	out := make([]ServiceProbe, len(r.probes))
	copy(out, r.probes)
	return out
}

// FakeProbe is a controllable service probe for tests and the demo CLI.
type FakeProbe struct {
	name       string
	mu         sync.Mutex
	fail       map[int]bool
	calls      []int
	readPolicy func(version int) bool
}

// NewFakeProbe creates a probe. readPolicy optionally rejects reads against
// closed or destroyed keys; use FailFor to make specific versions fail.
func NewFakeProbe(name string, readPolicy func(version int) bool) *FakeProbe {
	return &FakeProbe{name: name, fail: map[int]bool{}, readPolicy: readPolicy}
}

// FailFor marks a key version as failing verification.
func (p *FakeProbe) FailFor(version int) *FakeProbe {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fail[version] = true
	return p
}

// Name implements ServiceProbe.
func (p *FakeProbe) Name() string { return p.name }

// Verify implements ServiceProbe.
func (p *FakeProbe) Verify(_ context.Context, keyVersion int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, keyVersion)
	if p.fail[keyVersion] {
		return fmt.Errorf("service %s: verification failed for key version %d", p.name, keyVersion)
	}
	if p.readPolicy != nil && !p.readPolicy(keyVersion) {
		return fmt.Errorf("service %s: read denied for key version %d", p.name, keyVersion)
	}
	return nil
}

// Calls returns the key versions this probe was asked to verify.
func (p *FakeProbe) Calls() []int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]int(nil), p.calls...)
}
