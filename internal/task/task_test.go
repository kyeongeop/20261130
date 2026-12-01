package task

import (
	"testing"

	"logmasking/internal/policy"
)

func loadTenant(t *testing.T, tenantID string) policy.TenantPolicy {
	t.Helper()
	store, err := policy.Load("../../testdata/policies.json")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	tenant, err := store.Get(tenantID)
	if err != nil {
		t.Fatalf("Get %s: %v", tenantID, err)
	}
	return tenant
}

func TestRebindAlwaysRejected(t *testing.T) {
	payments := loadTenant(t, "team-payments")
	health := loadTenant(t, "team-health")
	bound := New("t1", payments)

	if err := bound.Rebind(health); err != ErrRuleSetLocked {
		t.Fatalf("rebind to other tenant: %v", err)
	}
	if err := bound.Rebind(payments); err != ErrRuleSetLocked {
		t.Fatalf("rebind to same tenant: %v", err)
	}
	if bound.TenantID() != "team-payments" {
		t.Fatalf("tenant changed to %s", bound.TenantID())
	}
}

func TestAddLineAndSnapshot(t *testing.T) {
	payments := loadTenant(t, "team-payments")
	bound := New("t2", payments)

	changed, err := bound.AddLine(`{"phone":"13800138000","user":"a"}`)
	if err != nil || !changed {
		t.Fatalf("AddLine changed=%v err=%v", changed, err)
	}
	if _, err := bound.AddLine("plain line"); err != nil {
		t.Fatalf("plain line: %v", err)
	}

	lines := bound.Lines()
	lines[0] = "mutated by caller"
	again := bound.Lines()
	if again[0] == "mutated by caller" {
		t.Fatal("Lines() did not return an isolated snapshot")
	}
	if bound.MaskedCount() != 1 {
		t.Fatalf("MaskedCount = %d, want 1", bound.MaskedCount())
	}
	if bound.Policy().TenantID != "team-payments" {
		t.Fatalf("bound policy tenant = %s", bound.Policy().TenantID)
	}
}
