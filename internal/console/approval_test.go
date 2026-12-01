package console

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

type fixture struct {
	store *Store
	svc   *Service
	alice User
	bob   User
	now   time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "console.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	users, _, err := store.EnsureAdmins(context.Background(), []AdminSeed{
		{Username: "alice", Password: "alice-password-123"},
		{Username: "bob", Password: "bob-password-1234"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SeedDemoKeys(context.Background()); err != nil {
		t.Fatal(err)
	}
	f := &fixture{
		store: store,
		svc:   NewService(store),
		alice: users[0],
		bob:   users[1],
		now:   time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC),
	}
	f.svc.PendingTTL = 15 * time.Minute
	f.svc.ExecutionTTL = 5 * time.Minute
	f.svc.Now = func() time.Time { return f.now }
	f.store.Now = f.svc.Now
	return f
}

func (f *fixture) firstKey(t *testing.T) Key {
	t.Helper()
	keys, err := f.store.ListKeys(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) == 0 {
		t.Fatal("expected a demo key")
	}
	return keys[0]
}

func (f *fixture) request(t *testing.T, action, target string, payload map[string]any) Approval {
	t.Helper()
	approval, err := f.svc.CreateApproval(context.Background(), f.alice, CreateApprovalInput{
		Action: action, TargetID: target, Payload: payload, Reason: "change requested by test",
	})
	if err != nil {
		t.Fatal(err)
	}
	return approval
}

func (f *fixture) approve(t *testing.T, id string) Approval {
	t.Helper()
	approval, err := f.svc.Approve(context.Background(), f.bob, id, "reviewed")
	if err != nil {
		t.Fatal(err)
	}
	return approval
}

func (f *fixture) execute(t *testing.T, id string) Approval {
	t.Helper()
	approval, err := f.svc.Execute(context.Background(), f.alice, id)
	if err != nil {
		t.Fatal(err)
	}
	return approval
}

func TestDestroyRequiresDifferentAdminAndExecutesOnce(t *testing.T) {
	f := newFixture(t)
	key := f.firstKey(t)
	approval := f.request(t, ActionDestroyKey, key.ID, nil)

	if _, err := f.svc.Approve(context.Background(), f.alice, approval.ID, ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("requester self-approval error = %v, want ErrForbidden", err)
	}
	approved := f.approve(t, approval.ID)
	if approved.Status != statusApproved {
		t.Fatalf("status = %s, want approved", approved.Status)
	}
	if _, err := f.svc.Execute(context.Background(), f.bob, approval.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("approver execution error = %v, want ErrForbidden", err)
	}
	executed := f.execute(t, approval.ID)
	if executed.Status != statusExecuted {
		t.Fatalf("status = %s, want executed", executed.Status)
	}
	destroyed, err := f.store.GetKey(context.Background(), key.ID)
	if err != nil {
		t.Fatal(err)
	}
	if destroyed.Status != "destroyed" || destroyed.DestroyedAt == nil {
		t.Fatalf("key was not destroyed: %+v", destroyed)
	}
	if _, err := f.svc.Execute(context.Background(), f.alice, approval.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("second execution error = %v, want ErrConflict", err)
	}
}

func TestShortenRotationWindowRequiresApproval(t *testing.T) {
	f := newFixture(t)
	key := f.firstKey(t)
	approval := f.request(t, ActionShortenRotation, key.ID, map[string]any{"window_days": float64(30)})
	if _, err := f.svc.Approve(context.Background(), f.alice, approval.ID, ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("self-approval error = %v, want ErrForbidden", err)
	}
	f.approve(t, approval.ID)

	before, _ := f.store.GetKey(context.Background(), key.ID)
	if before.RotationWindowDays != defaultRotationDays {
		t.Fatalf("window changed before execution: %d", before.RotationWindowDays)
	}
	f.execute(t, approval.ID)
	after, _ := f.store.GetKey(context.Background(), key.ID)
	if after.RotationWindowDays != 30 {
		t.Fatalf("window = %d, want 30", after.RotationWindowDays)
	}
	if _, err := f.svc.CreateApproval(context.Background(), f.alice, CreateApprovalInput{
		Action: ActionShortenRotation, TargetID: key.ID,
		Payload: map[string]any{"window_days": float64(30)}, Reason: "not actually shorter",
	}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("equal window error = %v, want ErrInvalid", err)
	}
}

func TestAuditDisableRequiresApprovalAndSuppressesNormalEvents(t *testing.T) {
	f := newFixture(t)
	approval := f.request(t, ActionDisableAudit, "", nil)
	f.approve(t, approval.ID)
	f.execute(t, approval.ID)

	enabled, err := f.store.AuditEnabled(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if enabled {
		t.Fatal("audit should be disabled after approved execution")
	}
	before, err := f.store.ListAudit(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	key := f.firstKey(t)
	if _, err := f.store.RotateKey(context.Background(), f.alice, key.ID); err != nil {
		t.Fatal(err)
	}
	after, err := f.store.ListAudit(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Events) != len(before.Events) {
		t.Fatalf("normal event was recorded while audit disabled: %d -> %d", len(before.Events), len(after.Events))
	}
	if _, err := f.svc.EnableAudit(context.Background(), f.bob); err != nil {
		t.Fatal(err)
	}
	reenabled, err := f.store.ListAudit(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if reenabled.Integrity != "ok" {
		t.Fatalf("audit integrity = %s, want ok", reenabled.Integrity)
	}
	if len(reenabled.Events) <= len(after.Events) {
		t.Fatal("audit re-enable event was not force-recorded")
	}
}
