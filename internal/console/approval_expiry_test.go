package console

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestExpiredPendingApprovalCannotBeApprovedAndMustBeRecreated(t *testing.T) {
	f := newFixture(t)
	key := f.firstKey(t)
	first := f.request(t, ActionDestroyKey, key.ID, nil)

	f.now = f.now.Add(16 * time.Minute)
	if _, err := f.svc.Approve(context.Background(), f.bob, first.ID, ""); !errors.Is(err, ErrExpired) {
		t.Fatalf("approve expired approval error = %v, want ErrExpired", err)
	}
	expired, err := f.svc.GetApproval(context.Background(), f.bob, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if expired.Status != statusExpired {
		t.Fatalf("status = %s, want expired", expired.Status)
	}
	if _, err := f.svc.Approve(context.Background(), f.bob, first.ID, ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("re-approve expired approval error = %v, want ErrConflict", err)
	}

	second := f.request(t, ActionDestroyKey, key.ID, nil)
	if second.ID == first.ID || second.Status != statusPending {
		t.Fatalf("replacement approval invalid: %+v", second)
	}
	f.approve(t, second.ID)
	f.execute(t, second.ID)
}

func TestExpiredExecutionWindowRequiresNewRequest(t *testing.T) {
	f := newFixture(t)
	key := f.firstKey(t)
	first := f.request(t, ActionDestroyKey, key.ID, nil)
	f.approve(t, first.ID)

	f.now = f.now.Add(6 * time.Minute)
	if _, err := f.svc.Execute(context.Background(), f.alice, first.ID); !errors.Is(err, ErrExpired) {
		t.Fatalf("execute after approval expiry error = %v, want ErrExpired", err)
	}
	expired, err := f.svc.GetApproval(context.Background(), f.alice, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if expired.Status != statusExpired {
		t.Fatalf("status = %s, want expired", expired.Status)
	}
	if _, err := f.svc.Execute(context.Background(), f.alice, first.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("re-execute expired approval error = %v, want ErrConflict", err)
	}

	second := f.request(t, ActionDestroyKey, key.ID, nil)
	if second.ID == first.ID {
		t.Fatal("expired approval was reused")
	}
	if second.Status != statusPending {
		t.Fatalf("new approval status = %s, want pending", second.Status)
	}
}

func TestApprovedActionRevalidatesCurrentState(t *testing.T) {
	f := newFixture(t)
	key := f.firstKey(t)
	approval := f.request(t, ActionShortenRotation, key.ID, map[string]any{"window_days": float64(30)})
	f.approve(t, approval.ID)

	if _, err := f.store.DB().Exec(`
		UPDATE keys SET rotation_window_days = 20 WHERE id = ?`, key.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Execute(context.Background(), f.alice, approval.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale execution error = %v, want ErrConflict", err)
	}
	current, err := f.store.GetKey(context.Background(), key.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.RotationWindowDays != 20 {
		t.Fatalf("window changed despite stale approval: %d", current.RotationWindowDays)
	}
}

func TestAuditChainDetectsTampering(t *testing.T) {
	f := newFixture(t)
	key := f.firstKey(t)
	approval := f.request(t, ActionDestroyKey, key.ID, nil)
	f.approve(t, approval.ID)
	f.execute(t, approval.ID)

	result, err := f.store.ListAudit(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.Integrity != "ok" {
		t.Fatalf("integrity = %s, want ok", result.Integrity)
	}
	if _, err := f.store.DB().Exec(`
		UPDATE audit_events SET detail = '{"tampered":true}'
		WHERE id = (SELECT MIN(id) FROM audit_events)`); err != nil {
		t.Fatal(err)
	}
	tampered, err := f.store.ListAudit(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if tampered.Integrity != "broken" {
		t.Fatalf("integrity = %s, want broken", tampered.Integrity)
	}
}
