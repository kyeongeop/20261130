package rotation

import (
	"context"
	"errors"
	"testing"
	"time"
)

type testClock struct {
	current time.Time
}

func (c *testClock) Now() time.Time {
	return c.current
}

func (c *testClock) Advance(duration time.Duration) {
	c.current = c.current.Add(duration)
}

func newTestService(t *testing.T) (*Service, *testClock) {
	t.Helper()
	store, err := OpenStore(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})
	clock := &testClock{current: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	service := NewService(store)
	service.now = clock.Now
	return service, clock
}

func stateSnapshot(t *testing.T, service *Service) State {
	t.Helper()
	state, err := service.State(context.Background())
	if err != nil {
		t.Fatalf("load state: %v", err)
	}
	return state
}

func findVersion(state State, number int) KeyVersion {
	for _, version := range state.Versions {
		if version.Version == number {
			return version
		}
	}
	return KeyVersion{}
}

func findConsumer(state State, id string) Consumer {
	for _, consumer := range state.Consumers {
		if consumer.ID == id {
			return consumer
		}
	}
	return Consumer{}
}

func containsInt(values []int, wanted int) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func TestRollingRotationPublishesBeforeSwitchingAndRetiresAfterObservation(t *testing.T) {
	service, clock := newTestService(t)
	initial := stateSnapshot(t, service)
	if version := findVersion(initial, 1); version.Status != VersionActive {
		t.Fatalf("initial version status = %q, want active", version.Status)
	}

	rotation, err := service.StartRotation(context.Background(), StartOptions{
		BatchSize:      2,
		ObserveSeconds: 30,
	})
	if err != nil {
		t.Fatalf("start rotation: %v", err)
	}
	if rotation.Status != RotationObserving {
		t.Fatalf("rotation status = %q, want observing", rotation.Status)
	}
	if rotation.CompletedBatches != 4 || rotation.TotalBatches != 4 {
		t.Fatalf("batch progress = %d/%d, want 4/4",
			rotation.CompletedBatches, rotation.TotalBatches)
	}
	if rotation.ObserveUntil == nil || !rotation.ObserveUntil.Equal(clock.Now().Add(30*time.Second)) {
		t.Fatalf("observe until = %v, want %v", rotation.ObserveUntil, clock.Now().Add(30*time.Second))
	}

	duringObservation := stateSnapshot(t, service)
	if old := findVersion(duringObservation, 1); old.Status != VersionActive {
		t.Fatalf("old version status = %q, want active during observation", old.Status)
	}
	if newer := findVersion(duringObservation, 2); newer.Status != VersionActive {
		t.Fatalf("new version status = %q, want active during observation", newer.Status)
	}
	for _, consumer := range duringObservation.Consumers {
		if consumer.WriteVersion != 2 {
			t.Errorf("%s writes v%d, want v2", consumer.ID, consumer.WriteVersion)
		}
		if !containsInt(consumer.ReadVersions, 1) || !containsInt(consumer.ReadVersions, 2) {
			t.Errorf("%s read versions = %v, want both v1 and v2", consumer.ID, consumer.ReadVersions)
		}
	}

	if _, err := service.FinalizeRotation(context.Background(), rotation.ID); !errors.Is(err, ErrObservationNotElapsed) {
		t.Fatalf("finalize before window error = %v, want ErrObservationNotElapsed", err)
	}
	clock.Advance(29 * time.Second)
	if err := service.FinalizeDue(context.Background()); err != nil {
		t.Fatalf("finalize at 29s: %v", err)
	}
	if current := stateSnapshot(t, service); current.Rotations[0].Status != RotationObserving {
		t.Fatalf("status at 29s = %q, want observing", current.Rotations[0].Status)
	}

	clock.Advance(2 * time.Second)
	if err := service.FinalizeDue(context.Background()); err != nil {
		t.Fatalf("finalize after window: %v", err)
	}
	completed := stateSnapshot(t, service)
	if completed.Rotations[0].Status != RotationCompleted {
		t.Fatalf("final status = %q, want completed", completed.Rotations[0].Status)
	}
	old := findVersion(completed, 1)
	if old.Status != VersionRetired || old.RetiredAt == nil {
		t.Fatalf("old version = %+v, want retired with timestamp", old)
	}
	if newer := findVersion(completed, 2); newer.Status != VersionActive {
		t.Fatalf("new version status = %q, want active", newer.Status)
	}
	for _, consumer := range completed.Consumers {
		if len(consumer.ReadVersions) != 1 || consumer.ReadVersions[0] != 2 {
			t.Errorf("%s read versions after retirement = %v, want [2]", consumer.ID, consumer.ReadVersions)
		}
	}

	keyring, err := service.ConsumerKeyring(context.Background(), "consumer-01")
	if err != nil {
		t.Fatalf("load keyring: %v", err)
	}
	if len(keyring.Readable) != 1 || keyring.Readable[0].Version != 2 {
		t.Fatalf("keyring after retirement = %+v, want only v2", keyring.Readable)
	}
	if keyring.WriteVersion != 2 {
		t.Fatalf("keyring write version = %d, want 2", keyring.WriteVersion)
	}
}

func TestBatchFailureStopsProgressAndPreservesCurrentState(t *testing.T) {
	service, clock := newTestService(t)
	ctx := context.Background()
	if err := service.SetConsumerHealth(ctx, "consumer-03", false); err != nil {
		t.Fatalf("mark consumer unhealthy: %v", err)
	}

	rotation, err := service.StartRotation(ctx, StartOptions{
		BatchSize:      2,
		ObserveSeconds: 20,
	})
	if err != nil {
		t.Fatalf("start rotation: %v", err)
	}
	if rotation.Status != RotationFailed {
		t.Fatalf("rotation status = %q, want failed", rotation.Status)
	}
	if rotation.FailedBatch == nil || *rotation.FailedBatch != 2 {
		t.Fatalf("failed batch = %v, want 2", rotation.FailedBatch)
	}
	if rotation.CompletedBatches != 1 {
		t.Fatalf("completed batches = %d, want 1", rotation.CompletedBatches)
	}
	if rotation.ObserveUntil != nil {
		t.Fatalf("observe until = %v, want nil after failure", rotation.ObserveUntil)
	}
	if len(rotation.Batches) != 4 {
		t.Fatalf("batch count = %d, want 4", len(rotation.Batches))
	}
	wantBatchStatus := []string{BatchSucceeded, BatchFailed, BatchPending, BatchPending}
	for index, batch := range rotation.Batches {
		if batch.Status != wantBatchStatus[index] {
			t.Errorf("batch %d status = %q, want %q",
				batch.BatchNo, batch.Status, wantBatchStatus[index])
		}
	}

	failed := stateSnapshot(t, service)
	if old := findVersion(failed, 1); old.Status != VersionActive {
		t.Fatalf("old version status = %q, want active", old.Status)
	}
	if newer := findVersion(failed, 2); newer.Status != VersionPublished {
		t.Fatalf("new version status = %q, want published", newer.Status)
	}
	for _, consumer := range failed.Consumers {
		wantWrite := 1
		if consumer.ID == "consumer-01" || consumer.ID == "consumer-02" {
			wantWrite = 2
		}
		if consumer.WriteVersion != wantWrite {
			t.Errorf("%s writes v%d, want v%d", consumer.ID, consumer.WriteVersion, wantWrite)
		}
		if !containsInt(consumer.ReadVersions, 1) || !containsInt(consumer.ReadVersions, 2) {
			t.Errorf("%s read versions = %v, want both versions", consumer.ID, consumer.ReadVersions)
		}
	}

	keyring, err := service.ConsumerKeyring(ctx, "consumer-08")
	if err != nil {
		t.Fatalf("load unswitched consumer keyring: %v", err)
	}
	if keyring.WriteVersion != 1 {
		t.Fatalf("unswitched consumer write version = %d, want 1", keyring.WriteVersion)
	}
	if len(keyring.Readable) != 2 || keyring.Readable[1].Version != 2 {
		t.Fatalf("unswitched consumer keyring = %+v, want readable v1 and v2", keyring.Readable)
	}

	if _, err := service.StartRotation(ctx, StartOptions{BatchSize: 2, ObserveSeconds: 5}); !errors.Is(err, ErrRotationInProgress) {
		t.Fatalf("new rotation after failure error = %v, want ErrRotationInProgress", err)
	}
	if _, err := service.FinalizeRotation(ctx, rotation.ID); !errors.Is(err, ErrRotationNotObservable) {
		t.Fatalf("finalize failed rotation error = %v, want ErrRotationNotObservable", err)
	}

	clock.Advance(10 * time.Minute)
	if err := service.FinalizeDue(ctx); err != nil {
		t.Fatalf("finalize due failed rotation: %v", err)
	}
	unchanged := stateSnapshot(t, service)
	if unchanged.Rotations[0].Status != RotationFailed {
		t.Fatalf("failed rotation changed to %q", unchanged.Rotations[0].Status)
	}
	if old := findVersion(unchanged, 1); old.Status != VersionActive {
		t.Fatalf("old version changed to %q after failure", old.Status)
	}

	if _, err := service.ResumeRotation(ctx, rotation.ID); !errors.Is(err, ErrFailedBatchUnhealthy) {
		t.Fatalf("resume with unhealthy consumer error = %v, want ErrFailedBatchUnhealthy", err)
	}
}

func TestFailedBatchCanResumeExplicitlyAfterRecovery(t *testing.T) {
	service, clock := newTestService(t)
	ctx := context.Background()
	if err := service.SetConsumerHealth(ctx, "consumer-03", false); err != nil {
		t.Fatalf("mark consumer unhealthy: %v", err)
	}
	rotation, err := service.StartRotation(ctx, StartOptions{
		BatchSize:      2,
		ObserveSeconds: 10,
	})
	if err != nil {
		t.Fatalf("start rotation: %v", err)
	}
	if rotation.Status != RotationFailed {
		t.Fatalf("rotation status = %q, want failed", rotation.Status)
	}

	if err := service.SetConsumerHealth(ctx, "consumer-03", true); err != nil {
		t.Fatalf("recover consumer: %v", err)
	}
	resumed, err := service.ResumeRotation(ctx, rotation.ID)
	if err != nil {
		t.Fatalf("resume rotation: %v", err)
	}
	if resumed.Status != RotationObserving {
		t.Fatalf("resumed status = %q, want observing", resumed.Status)
	}
	if resumed.CompletedBatches != resumed.TotalBatches {
		t.Fatalf("resumed progress = %d/%d, want complete",
			resumed.CompletedBatches, resumed.TotalBatches)
	}
	for _, batch := range resumed.Batches {
		if batch.Status != BatchSucceeded {
			t.Errorf("batch %d status = %q, want succeeded", batch.BatchNo, batch.Status)
		}
	}
	state := stateSnapshot(t, service)
	for _, consumer := range state.Consumers {
		if consumer.WriteVersion != 2 {
			t.Errorf("%s write version = %d, want 2", consumer.ID, consumer.WriteVersion)
		}
	}

	clock.Advance(11 * time.Second)
	if err := service.FinalizeDue(ctx); err != nil {
		t.Fatalf("finalize resumed rotation: %v", err)
	}
	final := stateSnapshot(t, service)
	if final.Rotations[0].Status != RotationCompleted {
		t.Fatalf("final status = %q, want completed", final.Rotations[0].Status)
	}
	if old := findVersion(final, 1); old.Status != VersionRetired {
		t.Fatalf("old version status = %q, want retired", old.Status)
	}
}
