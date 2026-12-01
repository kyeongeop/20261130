package policy

import (
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	store, err := Load("../../testdata/policies.json")
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}

	if len(store.List()) != 2 {
		t.Fatalf("expected 2 tenants, got %d", len(store.List()))
	}

	payments, err := store.Get("team-payments")
	if err != nil {
		t.Fatalf("Get team-payments: %v", err)
	}
	if payments.RetentionDays != 30 || len(payments.Fields) != 3 {
		t.Fatalf("unexpected payments policy: %+v", payments)
	}

	health, err := store.Get("team-health")
	if err != nil {
		t.Fatalf("Get team-health: %v", err)
	}
	if health.RetentionDays != 7 {
		t.Fatalf("expected 7 retention days, got %d", health.RetentionDays)
	}
}

func TestGetUnknownTenant(t *testing.T) {
	store, err := Load("../../testdata/policies.json")
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if _, err := store.Get("missing"); err != ErrTenantNotFound {
		t.Fatalf("expected ErrTenantNotFound, got %v", err)
	}
}

func TestNewStoreValidation(t *testing.T) {
	cases := []struct {
		name string
		in   TenantPolicy
		want error
	}{
		{"empty tenant", TenantPolicy{RetentionDays: 1}, ErrEmptyTenantID},
		{"bad retention", TenantPolicy{TenantID: "t", RetentionDays: 0}, ErrInvalidRetention},
		{"empty field", TenantPolicy{TenantID: "t", RetentionDays: 1, Fields: []FieldRule{{Action: ActionRedact}}}, ErrEmptyFieldName},
		{"duplicate field", TenantPolicy{TenantID: "t", RetentionDays: 1, Fields: []FieldRule{{Field: "a", Action: ActionRedact}, {Field: "a", Action: ActionHash}}}, ErrDuplicateField},
		{"bad action", TenantPolicy{TenantID: "t", RetentionDays: 1, Fields: []FieldRule{{Field: "a", Action: "unknown"}}}, ErrInvalidAction},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewStore([]TenantPolicy{tc.in}); err != tc.want {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
		})
	}
}

func TestRetentionCutoff(t *testing.T) {
	now := mustDate("2026-12-01T00:00:00Z")
	cutoff := RetentionCutoff(now, 7)
	want := mustDate("2026-11-24T00:00:00Z")
	if !cutoff.Equal(want) {
		t.Fatalf("expected %v, got %v", want, cutoff)
	}
}

func mustDate(value string) time.Time {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		panic(err)
	}
	return parsed
}
