package rotation

import (
	"context"
	"errors"
	"testing"
	"time"
)

type testClock struct {
	now time.Time
}

func (c *testClock) Now() time.Time { return c.now }

func (c *testClock) Advance(by time.Duration) { c.now = c.now.Add(by) }

func testService(t *testing.T) (*Service, *testClock, time.Time) {
	t.Helper()
	clock := &testClock{now: time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC)}
	return NewService(NewMemoryStore(), WithClock(clock.Now)), clock, clock.now
}

func addEnvironment(t *testing.T, service *Service, id string) Environment {
	t.Helper()
	environment, err := service.CreateEnvironment(context.Background(), id, id)
	if err != nil {
		t.Fatalf("create environment: %v", err)
	}
	return environment
}

func addPlan(t *testing.T, service *Service, environment, id string, version int64) Environment {
	t.Helper()
	environmentState, err := service.InstallPlan(context.Background(), environment, Plan{
		ID:        id,
		LineageID: "customer-rotation",
		Version:   version,
		Name:      "customer key rotation",
		Steps: []PlanStep{
			{Order: 1, Action: "stage", DelaySeconds: 300},
			{Order: 2, Action: "promote", DelaySeconds: 600},
		},
	})
	if err != nil {
		t.Fatalf("install plan: %v", err)
	}
	return environmentState
}

func rotate(t *testing.T, service *Service, environment string) KeyVersion {
	t.Helper()
	key, err := service.RotateKey(context.Background(), environment)
	if err != nil {
		t.Fatalf("rotate key: %v", err)
	}
	return key
}

func TestCopyPlanKeepsEnvironmentKeyLocal(t *testing.T) {
	service, _, _ := testService(t)
	addEnvironment(t, service, "test")
	addEnvironment(t, service, "prod")
	addPlan(t, service, "test", "test-plan-v1", 1)

	if _, err := service.SyncMany(context.Background(), SyncRequest{
		SourceEnvironment:  "test",
		TargetEnvironments: []string{"prod"},
	}); err != nil {
		t.Fatalf("initial sync: %v", err)
	}

	prodKey := rotate(t, service, "prod")
	sourceKey := rotate(t, service, "test")
	result, err := service.CopyPlan(context.Background(), CopyPlanRequest{
		SourceEnvironment: "test",
		TargetEnvironment: "prod",
	})
	if err != nil {
		t.Fatalf("copy plan: %v", err)
	}
	if result.KeyCopied {
		t.Fatal("copy operation reported a copied key")
	}
	if result.SourcePlanID == result.TargetPlanID {
		t.Fatal("copied plan reused the source plan id")
	}

	prod, err := service.store.GetEnvironment(context.Background(), "prod")
	if err != nil {
		t.Fatalf("load prod: %v", err)
	}
	if prod.CurrentKeyID != prodKey.ID {
		t.Fatalf("prod key changed: got %s want %s", prod.CurrentKeyID, prodKey.ID)
	}
	if sourceKey.ID == prodKey.ID {
		t.Fatal("source and target unexpectedly share a key id")
	}
}

func TestPauseAndRollbackAreIndependentPerEnvironment(t *testing.T) {
	service, clock, _ := testService(t)
	addEnvironment(t, service, "test")
	addEnvironment(t, service, "prod")
	addPlan(t, service, "test", "test-plan-v1", 1)
	if _, err := service.SyncMany(context.Background(), SyncRequest{
		SourceEnvironment:  "test",
		TargetEnvironments: []string{"prod"},
	}); err != nil {
		t.Fatalf("initial sync: %v", err)
	}
	prodKey1 := rotate(t, service, "prod")
	clock.Advance(time.Minute)
	addPlan(t, service, "test", "test-plan-v2", 2)
	clock.Advance(time.Minute)
	if _, err := service.SyncMany(context.Background(), SyncRequest{
		SourceEnvironment:  "test",
		TargetEnvironments: []string{"prod"},
	}); err != nil {
		t.Fatalf("sync v2: %v", err)
	}
	prodKey2 := rotate(t, service, "prod")

	if _, err := service.Pause(context.Background(), "prod"); err != nil {
		t.Fatalf("pause prod: %v", err)
	}
	testEnvironment, err := service.store.GetEnvironment(context.Background(), "test")
	if err != nil {
		t.Fatalf("load test: %v", err)
	}
	if testEnvironment.Paused {
		t.Fatal("pausing prod changed test")
	}

	if _, err := service.Rollback(context.Background(), "prod"); err != nil {
		t.Fatalf("rollback prod: %v", err)
	}
	prod, err := service.store.GetEnvironment(context.Background(), "prod")
	if err != nil {
		t.Fatalf("load prod after rollback: %v", err)
	}
	if prod.CurrentPlanVersion != 2 {
		t.Fatalf("prod plan version after rollback = %d, want 2", prod.CurrentPlanVersion)
	}
	if prod.CurrentKeyID != prodKey1.ID || prodKey2.ID == prodKey1.ID {
		t.Fatalf("prod key did not roll back to %s", prodKey1.ID)
	}
	if !prod.Paused {
		t.Fatal("rollback unexpectedly resumed prod")
	}

	testEnvironment, err = service.store.GetEnvironment(context.Background(), "test")
	if err != nil {
		t.Fatalf("load test after prod rollback: %v", err)
	}
	if testEnvironment.CurrentPlanVersion != 2 {
		t.Fatalf("prod rollback changed test plan: %d", testEnvironment.CurrentPlanVersion)
	}
	if _, err := service.Rollback(context.Background(), "test"); err != nil {
		t.Fatalf("independent test rollback failed: %v", err)
	}
}

func TestSyncToPausedEnvironmentMarksInterruptionTime(t *testing.T) {
	service, clock, _ := testService(t)
	addEnvironment(t, service, "test")
	addEnvironment(t, service, "prod")
	addPlan(t, service, "test", "test-plan-v1", 1)
	if _, err := service.SyncMany(context.Background(), SyncRequest{
		SourceEnvironment:  "test",
		TargetEnvironments: []string{"prod"},
	}); err != nil {
		t.Fatalf("initial sync: %v", err)
	}
	if _, err := service.Pause(context.Background(), "prod"); err != nil {
		t.Fatalf("pause prod: %v", err)
	}
	clock.Advance(30 * time.Second)
	addPlan(t, service, "test", "test-plan-v2", 2)

	clock.Advance(45 * time.Second)
	result, err := service.SyncMany(context.Background(), SyncRequest{
		SourceEnvironment:  "test",
		TargetEnvironments: []string{"prod"},
	})
	if err != nil {
		t.Fatalf("multi-environment sync: %v", err)
	}
	if len(result.Targets) != 1 {
		t.Fatalf("target count = %d", len(result.Targets))
	}
	target := result.Targets[0]
	if target.SyncStatus != SyncStatusOutOfSync {
		t.Fatalf("target sync status = %q", target.SyncStatus)
	}
	if target.OutOfSyncSince == nil {
		t.Fatal("interrupted propagation did not include out-of-sync time")
	}
	if target.KeyCopied {
		t.Fatal("sync reported copying a key")
	}

	dashboard, err := service.Dashboard(context.Background())
	if err != nil {
		t.Fatalf("dashboard: %v", err)
	}
	if len(dashboard.OutOfSyncEnvironments) != 1 || dashboard.OutOfSyncEnvironments[0] != "prod" {
		t.Fatalf("out-of-sync environments = %v", dashboard.OutOfSyncEnvironments)
	}
	var prodStatus EnvironmentStatus
	for _, status := range dashboard.Environments {
		if status.ID == "prod" {
			prodStatus = status
		}
	}
	if prodStatus.OutOfSyncSince == nil || prodStatus.OutOfSyncForSeconds == nil {
		t.Fatal("dashboard did not expose out-of-sync duration")
	}
	if *prodStatus.OutOfSyncForSeconds < 45 {
		t.Fatalf("out-of-sync duration = %d, want at least 45", *prodStatus.OutOfSyncForSeconds)
	}
	if prodStatus.PlanVersionLag != 1 {
		t.Fatalf("plan version lag = %d, want 1", prodStatus.PlanVersionLag)
	}
}

func TestRollbackWithoutPreviousPointIsReported(t *testing.T) {
	service, _, _ := testService(t)
	addEnvironment(t, service, "test")
	addPlan(t, service, "test", "test-plan-v1", 1)
	if _, err := service.Rollback(context.Background(), "test"); !errors.Is(err, ErrNoRollbackPoint) {
		t.Fatalf("rollback error = %v, want ErrNoRollbackPoint", err)
	}
}
