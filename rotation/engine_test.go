package rotation

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func testConfig() ServiceConfig {
	return ServiceConfig{
		ServiceID:  "payments-api",
		Namespace:  "production",
		ConfigName: "payments-api",
		SecretName: "payments-signing-key",
		KeyName:    "payments-signing",
		Version:    7,
	}
}

func allPermissions() []string {
	return []string{PermissionRead, PermissionWrite, PermissionDerive, PermissionRollback}
}

func fixedRunner(store SecretStore) *Runner {
	runner := NewRunner(store)
	runner.NewID = func() (string, error) { return "fixed-id", nil }
	return runner
}

func findStep(report RehearsalReport, step Step) (StepResult, bool) {
	for _, result := range report.Steps {
		if result.Step == step {
			return result, true
		}
	}
	return StepResult{}, false
}

func requireStep(t *testing.T, report RehearsalReport, step Step, status StepStatus) StepResult {
	t.Helper()
	result, ok := findStep(report, step)
	if !ok {
		t.Fatalf("step %q missing from report: %+v", step, report.Steps)
	}
	if result.Status != status {
		t.Fatalf("step %q status = %q, want %q: %+v", step, result.Status, status, result)
	}
	return result
}

func TestRehearsePassesAllStepsAndCleansUp(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	productionRef := SecretRef{Namespace: "production", Name: "payments-signing-key"}
	if err := store.CopyServiceConfig(ctx, testConfig(), "production"); err != nil {
		t.Fatal(err)
	}
	production, err := store.WriteSecret(ctx, productionRef, []byte("production-secret-material"))
	if err != nil {
		t.Fatal(err)
	}

	report := fixedRunner(store).Rehearse(ctx, RehearsalRequest{
		Config:      testConfig(),
		Permissions: allPermissions(),
	})

	if report.Status != StatusPassed {
		t.Fatalf("status = %q, failures = %+v", report.Status, report.Failures)
	}
	if report.TemporaryNamespace != "rehearsal-payments-api-fixed-id" {
		t.Fatalf("temporary namespace = %q", report.TemporaryNamespace)
	}
	for _, step := range []Step{StepPrepare, StepRead, StepWrite, StepDerive, StepRollback, StepCleanup} {
		requireStep(t, report, step, StatusPassed)
	}
	if len(report.MissingPermissions) != 0 {
		t.Fatalf("missing permissions = %+v", report.MissingPermissions)
	}
	if !report.ProductionSecretsUnchanged || !report.ProductionAuditUnchanged {
		t.Fatalf("isolation flags = secrets:%v audit:%v", report.ProductionSecretsUnchanged, report.ProductionAuditUnchanged)
	}

	after, err := store.ReadSecret(ctx, productionRef)
	if err != nil {
		t.Fatalf("read production secret after rehearsal: %v", err)
	}
	if after.Version != production.Version || !bytes.Equal(after.Data, production.Data) {
		t.Fatal("production secret changed during rehearsal")
	}
	if _, err := store.ReadSecret(ctx, SecretRef{Namespace: report.TemporaryNamespace, Name: testConfig().SecretName}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("temporary namespace still contains data: %v", err)
	}
}

func TestRehearseReportsEveryMissingPermission(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryStore()
	report := fixedRunner(store).Rehearse(ctx, RehearsalRequest{Config: testConfig()})

	if report.Status != StatusFailed {
		t.Fatalf("status = %q", report.Status)
	}
	if len(report.MissingPermissions) != 4 {
		t.Fatalf("missing permissions = %+v", report.MissingPermissions)
	}
	want := []string{PermissionRead, PermissionWrite, PermissionDerive, PermissionRollback}
	for i, permission := range want {
		if report.MissingPermissions[i].Permission != permission {
			t.Fatalf("missing[%d] = %+v, want %s", i, report.MissingPermissions[i], permission)
		}
	}
	for _, step := range []Step{StepRead, StepWrite, StepDerive, StepRollback} {
		requireStep(t, report, step, StatusFailed)
	}
	requireStep(t, report, StepCleanup, StatusPassed)
	if report.FailedStep != StepRead {
		t.Fatalf("failed step = %q, want read", report.FailedStep)
	}
	if !strings.Contains(report.FailureLocation, "rehearsal-payments-api-fixed-id") ||
		!strings.Contains(report.FailureLocation, "/operation/read") {
		t.Fatalf("failure location = %q", report.FailureLocation)
	}
}

type deriveFaultStore struct {
	SecretStore
}

func (s *deriveFaultStore) DeriveKey(context.Context, SecretRef, []byte) (SecretVersion, error) {
	return SecretVersion{}, errors.New("KMS derive rejected")
}

func TestRehearseReportsFailureLocationAndStillRollsBack(t *testing.T) {
	ctx := context.Background()
	store := &deriveFaultStore{SecretStore: NewMemoryStore()}
	report := fixedRunner(store).Rehearse(ctx, RehearsalRequest{
		Config:      testConfig(),
		Permissions: allPermissions(),
	})

	if report.Status != StatusFailed {
		t.Fatalf("status = %q", report.Status)
	}
	if report.FailedStep != StepDerive {
		t.Fatalf("failed step = %q, want derive", report.FailedStep)
	}
	if !strings.Contains(report.FailureLocation, report.TemporaryNamespace) ||
		!strings.Contains(report.FailureLocation, "/operation/derive") {
		t.Fatalf("failure location = %q", report.FailureLocation)
	}
	derived := requireStep(t, report, StepDerive, StatusFailed)
	if derived.Message != "KMS derive rejected" {
		t.Fatalf("derive message = %q", derived.Message)
	}
	requireStep(t, report, StepRollback, StatusPassed)
	requireStep(t, report, StepCleanup, StatusPassed)
}

type writeFaultStore struct {
	SecretStore
}

func (s *writeFaultStore) WriteSecret(context.Context, SecretRef, []byte) (SecretVersion, error) {
	return SecretVersion{}, errors.New("secret write denied by backend")
}

func TestWriteFailureSkipsDeriveButRunsRollback(t *testing.T) {
	ctx := context.Background()
	store := &writeFaultStore{SecretStore: NewMemoryStore()}
	report := fixedRunner(store).Rehearse(ctx, RehearsalRequest{
		Config:      testConfig(),
		Permissions: allPermissions(),
	})

	requireStep(t, report, StepWrite, StatusFailed)
	requireStep(t, report, StepDerive, StatusSkipped)
	requireStep(t, report, StepRollback, StatusPassed)
	if report.FailedStep != StepWrite {
		t.Fatalf("failed step = %q, want write", report.FailedStep)
	}
}

func TestInvalidConfigFailsBeforeStoreMutation(t *testing.T) {
	store := &recordingStore{inner: NewMemoryStore()}
	report := fixedRunner(store).Rehearse(context.Background(), RehearsalRequest{
		Config:      ServiceConfig{},
		Permissions: allPermissions(),
	})

	if report.Status != StatusFailed || len(report.Failures) != 6 {
		t.Fatalf("report = %+v", report)
	}
	if report.FailureLocation != "config.service_id" {
		t.Fatalf("failure location = %q", report.FailureLocation)
	}
	if report.TemporaryNamespace != "" {
		t.Fatalf("temporary namespace created for invalid config: %q", report.TemporaryNamespace)
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.calls) != 0 {
		t.Fatalf("store was called for invalid config: %+v", store.calls)
	}
}
