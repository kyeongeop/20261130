package rotation

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"sync"
)

type memorySecret struct {
	versions map[int][]byte
	active   int
	next     int
}

// MemoryStore is a concurrency-safe in-memory SecretStore for tests and local
// console runs. CopyServiceConfig seeds a synthetic baseline and never reads
// the source namespace's secret data.
type MemoryStore struct {
	mu      sync.RWMutex
	configs map[string]ServiceConfig
	secrets map[string]map[string]*memorySecret
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		configs: make(map[string]ServiceConfig),
		secrets: make(map[string]map[string]*memorySecret),
	}
}

func cloneConfig(config ServiceConfig) ServiceConfig {
	copied := config
	if config.Labels != nil {
		copied.Labels = make(map[string]string, len(config.Labels))
		for key, value := range config.Labels {
			copied.Labels[key] = value
		}
	}
	return copied
}

func copyBytes(data []byte) []byte {
	return append([]byte(nil), data...)
}

func syntheticBaseline(config ServiceConfig, destination string) []byte {
	sum := sha256.Sum256([]byte("rehearsal-baseline\x00" + config.ServiceID + "\x00" + destination + "\x00" + config.SecretName))
	return sum[:]
}

func (m *MemoryStore) CopyServiceConfig(_ context.Context, config ServiceConfig, destination string) error {
	if destination == "" {
		return fmt.Errorf("copy service config: empty destination namespace")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.configs[destination]; exists {
		return fmt.Errorf("copy service config: namespace %q already exists", destination)
	}
	copied := cloneConfig(config)
	copied.Namespace = destination
	m.configs[destination] = copied
	m.secrets[destination] = map[string]*memorySecret{
		config.SecretName: {
			versions: map[int][]byte{1: syntheticBaseline(config, destination)},
			active:   1,
			next:     2,
		},
	}
	return nil
}

func (m *MemoryStore) ReadSecret(_ context.Context, ref SecretRef) (SecretVersion, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	secret, err := m.lookup(ref)
	if err != nil {
		return SecretVersion{}, err
	}
	return SecretVersion{Version: secret.active, Data: copyBytes(secret.versions[secret.active])}, nil
}

func (m *MemoryStore) WriteSecret(_ context.Context, ref SecretRef, data []byte) (SecretVersion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	secret, err := m.lookup(ref)
	if err != nil {
		return SecretVersion{}, err
	}
	version := secret.next
	secret.next++
	secret.versions[version] = copyBytes(data)
	secret.active = version
	return SecretVersion{Version: version, Data: copyBytes(data)}, nil
}

func (m *MemoryStore) DeriveKey(_ context.Context, ref SecretRef, derivationContext []byte) (SecretVersion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	secret, err := m.lookup(ref)
	if err != nil {
		return SecretVersion{}, err
	}
	mac := hmac.New(sha256.New, secret.versions[secret.active])
	_, _ = mac.Write(derivationContext)
	derived := mac.Sum(nil)
	version := secret.next
	secret.next++
	secret.versions[version] = copyBytes(derived)
	secret.active = version
	return SecretVersion{Version: version, Data: copyBytes(derived)}, nil
}

func (m *MemoryStore) RollbackSecret(_ context.Context, ref SecretRef, version int) (SecretVersion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	secret, err := m.lookup(ref)
	if err != nil {
		return SecretVersion{}, err
	}
	data, ok := secret.versions[version]
	if !ok {
		return SecretVersion{}, fmt.Errorf("rollback %s: version %d: %w", ref, version, ErrNotFound)
	}
	secret.active = version
	return SecretVersion{Version: version, Data: copyBytes(data)}, nil
}

func (m *MemoryStore) DeleteNamespace(_ context.Context, namespace string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	delete(m.configs, namespace)
	delete(m.secrets, namespace)
	return nil
}

func (m *MemoryStore) lookup(ref SecretRef) (*memorySecret, error) {
	namespace, ok := m.secrets[ref.Namespace]
	if !ok {
		return nil, fmt.Errorf("%s: %w", ref, ErrNotFound)
	}
	secret, ok := namespace[ref.Name]
	if !ok {
		return nil, fmt.Errorf("%s: %w", ref, ErrNotFound)
	}
	return secret, nil
}
