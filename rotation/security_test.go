package rotation

import (
	"context"
	"errors"
	"sync"
	"testing"
)

func TestGuardRejectsEveryProductionOperation(t *testing.T) {
	guard := guardStore(NewMemoryStore(), "production")
	productionRef := SecretRef{Namespace: "production", Name: "signing-key"}

	if err := guard.CopyServiceConfig(context.Background(), testConfig(), "production"); !errors.Is(err, ErrProductionMutation) {
		t.Fatalf("copy error = %v", err)
	}
	if _, err := guard.ReadSecret(context.Background(), productionRef); !errors.Is(err, ErrProductionMutation) {
		t.Fatalf("read error = %v", err)
	}
	if _, err := guard.WriteSecret(context.Background(), productionRef, []byte("changed")); !errors.Is(err, ErrProductionMutation) {
		t.Fatalf("write error = %v", err)
	}
	if _, err := guard.DeriveKey(context.Background(), productionRef, nil); !errors.Is(err, ErrProductionMutation) {
		t.Fatalf("derive error = %v", err)
	}
	if _, err := guard.RollbackSecret(context.Background(), productionRef, 1); !errors.Is(err, ErrProductionMutation) {
		t.Fatalf("rollback error = %v", err)
	}
	if err := guard.DeleteNamespace(context.Background(), "production"); !errors.Is(err, ErrProductionMutation) {
		t.Fatalf("delete error = %v", err)
	}
}

type namespacedCall struct {
	operation string
	namespace string
}

type recordingStore struct {
	inner SecretStore
	mu    sync.Mutex
	calls []namespacedCall
}

func (s *recordingStore) record(operation, namespace string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, namespacedCall{operation: operation, namespace: namespace})
}

func (s *recordingStore) CopyServiceConfig(ctx context.Context, config ServiceConfig, destination string) error {
	s.record("copy", destination)
	return s.inner.CopyServiceConfig(ctx, config, destination)
}

func (s *recordingStore) ReadSecret(ctx context.Context, ref SecretRef) (SecretVersion, error) {
	s.record("read", ref.Namespace)
	return s.inner.ReadSecret(ctx, ref)
}

func (s *recordingStore) WriteSecret(ctx context.Context, ref SecretRef, data []byte) (SecretVersion, error) {
	s.record("write", ref.Namespace)
	return s.inner.WriteSecret(ctx, ref, data)
}

func (s *recordingStore) DeriveKey(ctx context.Context, ref SecretRef, derivationContext []byte) (SecretVersion, error) {
	s.record("derive", ref.Namespace)
	return s.inner.DeriveKey(ctx, ref, derivationContext)
}

func (s *recordingStore) RollbackSecret(ctx context.Context, ref SecretRef, version int) (SecretVersion, error) {
	s.record("rollback", ref.Namespace)
	return s.inner.RollbackSecret(ctx, ref, version)
}

func (s *recordingStore) DeleteNamespace(ctx context.Context, namespace string) error {
	s.record("delete", namespace)
	return s.inner.DeleteNamespace(ctx, namespace)
}

func TestRehearsalOperationsNeverTargetProductionNamespace(t *testing.T) {
	store := &recordingStore{inner: NewMemoryStore()}
	report := fixedRunner(store).Rehearse(context.Background(), RehearsalRequest{
		Config:      testConfig(),
		Permissions: allPermissions(),
	})
	if report.Status != StatusPassed {
		t.Fatalf("status = %q, failures = %+v", report.Status, report.Failures)
	}

	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.calls) == 0 {
		t.Fatal("store was not called")
	}
	for _, call := range store.calls {
		if call.namespace != report.TemporaryNamespace {
			t.Fatalf("%s used namespace %q, want temporary %q", call.operation, call.namespace, report.TemporaryNamespace)
		}
	}
}

func TestPermissionSetSupportsNamespaceWildcard(t *testing.T) {
	set := PermissionSet{"rehearsal-*:*"}
	if !set.Can(context.Background(), "rehearsal-payments-api-fixed-id", PermissionRead) {
		t.Fatal("namespace wildcard did not grant permission")
	}
	if set.Can(context.Background(), "production", PermissionRead) {
		t.Fatal("namespace wildcard leaked into production")
	}

	productionOnly := PermissionSet{"production:" + PermissionRead}
	if productionOnly.Can(context.Background(), "rehearsal-payments-api-fixed-id", PermissionRead) {
		t.Fatal("production-scoped grant leaked into the rehearsal namespace")
	}
	if !productionOnly.Can(context.Background(), "production", PermissionRead) {
		t.Fatal("production-scoped grant did not apply to production")
	}
}
