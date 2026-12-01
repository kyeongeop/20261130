package rotation_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"keyrotation/internal/jsonstore"
	"keyrotation/internal/rotation"
)

type harness struct {
	db       *sql.DB
	store    *rotation.Store
	keys     *rotation.MemoryKeyStore
	registry *rotation.StaticRegistry
	probes   []*rotation.FakeProbe
	console  *rotation.Console
	events   []rotation.Event
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rotation.json")
	db, err := sql.Open(jsonstore.DriverName, path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })

	store, err := rotation.NewStore(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	keys := rotation.NewMemoryKeyStore()
	ctx := context.Background()
	if _, err := keys.Seed(ctx); err != nil {
		t.Fatal(err)
	}
	readPolicy := func(version int) bool {
		v, err := keys.Get(ctx, version)
		return err == nil && v.ReadOpen && !v.Destroyed
	}
	probes := []*rotation.FakeProbe{
		rotation.NewFakeProbe("auth", readPolicy),
		rotation.NewFakeProbe("billing", readPolicy),
		rotation.NewFakeProbe("inventory", readPolicy),
	}
	services := make([]rotation.ServiceProbe, len(probes))
	for i, p := range probes {
		services[i] = p
	}
	registry := rotation.NewStaticRegistry(services...)
	h := &harness{db: db, store: store, keys: keys, registry: registry, probes: probes}
	h.console = rotation.NewConsole(store, keys, registry, sinkFunc(func(_ context.Context, ev rotation.Event) {
		h.events = append(h.events, ev)
	}))
	return h
}

type sinkFunc func(ctx context.Context, ev rotation.Event)

func (f sinkFunc) Record(ctx context.Context, ev rotation.Event) { f(ctx, ev) }

// advance moves the rotation to the target stage, failing the test on error.
func (h *harness) advance(t *testing.T, id string, target rotation.Stage) {
	t.Helper()
	for {
		r, err := h.console.Get(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if r.CurrentStage == target {
			return
		}
		if _, err := h.console.Advance(context.Background(), id); err != nil {
			t.Fatalf("advance toward %s: %v", target, err)
		}
	}
}

func TestStartCreatesNewKeyAndKeepsOldReadable(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	r, err := h.console.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if r.CurrentStage != rotation.StageGenerate || r.Status != rotation.StatusInProgress {
		t.Fatalf("unexpected initial state: %s/%s", r.CurrentStage, r.Status)
	}
	versions, err := h.keys.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) != 2 {
		t.Fatalf("versions = %d, want 2", len(versions))
	}
	old, neu := versions[0], versions[1]
	if !old.Active || !old.ReadOpen {
		t.Fatalf("old key must stay active and readable: %+v", old)
	}
	if neu.Active || !neu.ReadOpen {
		t.Fatalf("new key must be inactive but readable: %+v", neu)
	}
}

func TestHappyPathCompletesRotation(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	r, err := h.console.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for r.CurrentStage != rotation.StageComplete {
		r, err = h.console.Advance(ctx, r.ID)
		if err != nil {
			t.Fatalf("advance: %v", err)
		}
	}
	if r.Status != rotation.StatusComplete {
		t.Fatalf("status = %s, want complete", r.Status)
	}
	old, err := h.keys.Get(ctx, r.OldVersion)
	if err != nil {
		t.Fatal(err)
	}
	if !old.Destroyed || old.ReadOpen {
		t.Fatalf("old key should be destroyed and unreadable: %+v", old)
	}
	neu, err := h.keys.Get(ctx, r.NewVersion)
	if err != nil {
		t.Fatal(err)
	}
	if !neu.Active || !neu.ReadOpen {
		t.Fatalf("new key should be active and readable: %+v", neu)
	}
}

func TestVerificationFailureAutoRollsBackAndReopensOldRead(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	r, err := h.console.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Rollout succeeds; verification against the new key fails on one service.
	h.advance(t, r.ID, rotation.StageRollout)
	h.probes[1].FailFor(r.NewVersion)

	_, err = h.console.Advance(ctx, r.ID)
	if err == nil {
		t.Fatal("expected verification failure")
	}
	got, err := h.console.Get(ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != rotation.StatusRolledBack {
		t.Fatalf("status = %s, want rolled_back", got.Status)
	}
	if got.CurrentStage != rotation.StageRollout {
		t.Fatalf("current stage = %s, want rollback target rollout_new_key", got.CurrentStage)
	}
	old, err := h.keys.Get(ctx, r.OldVersion)
	if err != nil {
		t.Fatal(err)
	}
	if !old.ReadOpen || !old.Active {
		t.Fatalf("old key must be active and readable after rollback: %+v", old)
	}
	neu, err := h.keys.Get(ctx, r.NewVersion)
	if err != nil {
		t.Fatal(err)
	}
	if neu.Active {
		t.Fatal("new key must be demoted after rollback")
	}
	// Every known service must have been re-verified against the old version.
	for _, probe := range h.probes {
		var sawOld bool
		for _, v := range probe.Calls() {
			if v == r.OldVersion {
				sawOld = true
			}
		}
		if !sawOld {
			t.Fatalf("service %s was never re-verified with old version %d", probe.Name(), r.OldVersion)
		}
	}
}

func TestExplicitRollbackBeforeDestruction(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	r, err := h.console.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	h.advance(t, r.ID, rotation.StageVerifyAll)

	got, err := h.console.Rollback(ctx, r.ID)
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if got.Status != rotation.StatusRolledBack || got.CurrentStage != rotation.StageRollout {
		t.Fatalf("unexpected state after rollback: %s/%s", got.Status, got.CurrentStage)
	}
	if got.RollbackStage != rotation.StageVerifyAll {
		t.Fatalf("rollback stage = %q, want verify_all_services", got.RollbackStage)
	}
	events, err := h.console.Journal(ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	var hasComplete bool
	for _, ev := range events {
		if ev.Action == "rollback_complete" && ev.Success {
			hasComplete = true
		}
	}
	if !hasComplete {
		t.Fatal("journal missing successful rollback_complete event")
	}
}

func TestRollbackFromRevokeStageReopensOldRead(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	// Force the revoke stage to fail by destroying the old key out of band so
	// SetRead rejects it; the console must still roll back to the prior stage
	// through the manual-free path as long as destruction has not formally
	// begun within the rotation.
	r, err := h.console.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	h.advance(t, r.ID, rotation.StageVerifyAll)

	// Reaching revoke normally first, then ask for an explicit rollback there.
	if _, err := h.console.Advance(ctx, r.ID); err != nil {
		t.Fatalf("enter revoke stage: %v", err)
	}
	got, err := h.console.Rollback(ctx, r.ID)
	if err != nil {
		t.Fatalf("rollback from revoke: %v", err)
	}
	if got.Status != rotation.StatusRolledBack || got.CurrentStage != rotation.StageVerifyAll {
		t.Fatalf("unexpected state: %s/%s", got.Status, got.CurrentStage)
	}
	old, err := h.keys.Get(ctx, r.OldVersion)
	if err != nil {
		t.Fatal(err)
	}
	if !old.ReadOpen || !old.Active {
		t.Fatalf("old key must be reopened and active: %+v", old)
	}
}

func TestRollbackBlockedOnceDestructionStarted(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	r, err := h.console.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	h.advance(t, r.ID, rotation.StageRevokeRead)

	// Reaching the destruction stage makes automatic rollback impossible.
	_, err = h.console.Advance(ctx, r.ID)
	if err != nil {
		t.Fatalf("enter destruction stage: %v", err)
	}
	got, err := h.console.Get(ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.CurrentStage != rotation.StageDestroyOld {
		t.Fatalf("stage = %s, want destroy_old_key", got.CurrentStage)
	}

	_, err = h.console.Rollback(ctx, r.ID)
	if !errors.Is(err, rotation.ErrManualRecoveryRequired) {
		t.Fatalf("err = %v, want ErrManualRecoveryRequired", err)
	}
	got, err = h.console.Get(ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != rotation.StatusManualRecovery {
		t.Fatalf("status = %s, want manual_recovery", got.Status)
	}
	task, err := h.console.RecoveryTask(ctx, r.ID)
	if err != nil {
		t.Fatalf("recovery task: %v", err)
	}
	if task.Resolved || task.OldVersion != r.OldVersion {
		t.Fatalf("unexpected recovery task: %+v", task)
	}

	// A second rollback attempt remains blocked.
	if _, err := h.console.Rollback(ctx, r.ID); !errors.Is(err, rotation.ErrManualRecoveryRequired) {
		t.Fatalf("second rollback err = %v", err)
	}

	resolved, err := h.console.ResolveRecovery(ctx, r.ID, "restored key from offline backup")
	if err != nil {
		t.Fatalf("resolve recovery: %v", err)
	}
	if !resolved.Resolved || !resolved.ResolvedAt.Valid {
		t.Fatalf("recovery task not resolved: %+v", resolved)
	}
}

func TestDestructionFailureBlocksAndOpensRecovery(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	r, err := h.console.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	h.advance(t, r.ID, rotation.StageRevokeRead)

	// Destroy the old key out of band so the stage operation fails on an
	// already-destroyed version.
	if err := h.keys.Destroy(ctx, r.OldVersion); err != nil {
		t.Fatal(err)
	}
	_, err = h.console.Advance(ctx, r.ID)
	if !errors.Is(err, rotation.ErrManualRecoveryRequired) {
		t.Fatalf("err = %v, want manual recovery", err)
	}
	got, _ := h.console.Get(ctx, r.ID)
	if got.Status != rotation.StatusManualRecovery {
		t.Fatalf("status = %s, want manual_recovery", got.Status)
	}
}

func TestInvalidTransitionsRejected(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	r, err := h.console.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.console.Rollback(ctx, r.ID); !errors.Is(err, rotation.ErrNoRollback) {
		t.Fatalf("rollback at generate: %v", err)
	}
	if _, err := h.console.Get(ctx, "rot-does-not-exist"); !errors.Is(err, rotation.ErrRotationNotFound) {
		t.Fatalf("missing rotation err = %v", err)
	}
}
