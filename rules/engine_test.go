package rules

import (
	"testing"
	"time"
)

func intPtr(value int) *int { return &value }

func timePtr(value string) *time.Time {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		panic(err)
	}
	return &parsed
}

func mustEngine(t *testing.T, cfg Config) *Engine {
	t.Helper()
	engine, err := NewEngine(cfg)
	if err != nil {
		t.Fatalf("NewEngine() error = %v", err)
	}
	return engine
}

func matchEvent(message string) Event {
	return Event{
		ID:     "evt-1",
		Fields: map[string]any{"message": message},
	}
}

func TestPackageDefaultAndRuleOverride(t *testing.T) {
	engine := mustEngine(t, Config{
		Packages: []Package{{ID: "pkg", DefaultPriority: 100}},
		Rules: []Rule{
			{ID: "default", PackageID: "pkg", Pattern: "alert"},
			{ID: "override", PackageID: "pkg", Pattern: "alert", Priority: intPtr(250)},
		},
	})

	result := engine.EvaluateAt(matchEvent("alert"), timePtr("2026-12-01T00:00:00Z").UTC())

	if result.PrimaryRule == nil || result.PrimaryRule.RuleID != "override" {
		t.Fatalf("PrimaryRule = %+v, want override", result.PrimaryRule)
	}
	if result.PrimaryRule.Priority != 250 || result.PrimaryRule.PriorityFrom != PriorityRuleOverride {
		t.Errorf("primary priority = %d/%s, want 250/%s",
			result.PrimaryRule.Priority, result.PrimaryRule.PriorityFrom, PriorityRuleOverride)
	}
	if len(result.Suppressed) != 1 {
		t.Fatalf("len(Suppressed) = %d, want 1", len(result.Suppressed))
	}
	suppressed := result.Suppressed[0]
	if suppressed.RuleID != "default" || suppressed.Priority != 100 {
		t.Errorf("suppressed = %+v, want default/100", suppressed)
	}
	if suppressed.PriorityFrom != PriorityPackageDefault {
		t.Errorf("suppressed priority source = %s, want %s", suppressed.PriorityFrom, PriorityPackageDefault)
	}
	if suppressed.Reason != "lower_priority" {
		t.Errorf("suppressed reason = %q, want lower_priority", suppressed.Reason)
	}
}

func TestExplicitSuppressionHasPrecedence(t *testing.T) {
	engine := mustEngine(t, Config{
		Packages: []Package{{ID: "pkg", DefaultPriority: 100}},
		Rules: []Rule{
			{ID: "authority", PackageID: "pkg", Pattern: "alert", Priority: intPtr(10)},
			{ID: "duplicate", PackageID: "pkg", Pattern: "alert", Priority: intPtr(900)},
		},
		Suppressions: []Suppression{{
			ID:           "sup-1",
			SourceRuleID: "authority",
			TargetRuleID: "duplicate",
		}},
	})

	result := engine.EvaluateAt(matchEvent("alert"), timePtr("2026-12-01T00:00:00Z").UTC())

	if result.PrimaryRule == nil || result.PrimaryRule.RuleID != "authority" {
		t.Fatalf("PrimaryRule = %+v, want authority", result.PrimaryRule)
	}
	if len(result.Suppressed) != 1 || result.Suppressed[0].RuleID != "duplicate" {
		t.Fatalf("Suppressed = %+v, want duplicate", result.Suppressed)
	}
	suppressed := result.Suppressed[0]
	if suppressed.Reason != "explicit_suppression" {
		t.Errorf("reason = %q, want explicit_suppression", suppressed.Reason)
	}
	if len(suppressed.SuppressedBy) != 1 || suppressed.SuppressedBy[0] != "authority" {
		t.Errorf("SuppressedBy = %v, want [authority]", suppressed.SuppressedBy)
	}
}

func TestSuppressionExpiryReturnsTargetToPriorityOrder(t *testing.T) {
	engine := mustEngine(t, Config{
		Packages: []Package{{ID: "pkg", DefaultPriority: 100}},
		Rules: []Rule{
			{ID: "authority", PackageID: "pkg", Pattern: "alert", Priority: intPtr(10)},
			{ID: "duplicate", PackageID: "pkg", Pattern: "alert", Priority: intPtr(900)},
		},
		Suppressions: []Suppression{{
			ID:           "sup-1",
			SourceRuleID: "authority",
			TargetRuleID: "duplicate",
			ExpiresAt:    timePtr("2026-12-10T00:00:00Z"),
		}},
	})

	before := engine.EvaluateAt(matchEvent("alert"), timePtr("2026-12-09T23:59:59Z").UTC())
	if before.PrimaryRule.RuleID != "authority" {
		t.Errorf("before expiry primary = %s, want authority", before.PrimaryRule.RuleID)
	}
	after := engine.EvaluateAt(matchEvent("alert"), timePtr("2026-12-10T00:00:00Z").UTC())
	if after.PrimaryRule.RuleID != "duplicate" {
		t.Errorf("at expiry primary = %s, want duplicate", after.PrimaryRule.RuleID)
	}
}

func TestExceptionDisablesSuppressionUntilExpiry(t *testing.T) {
	engine := mustEngine(t, Config{
		Packages: []Package{{ID: "pkg", DefaultPriority: 100}},
		Rules: []Rule{
			{ID: "authority", PackageID: "pkg", Pattern: "alert", Priority: intPtr(10)},
			{ID: "temporary", PackageID: "pkg", Pattern: "alert", Priority: intPtr(900)},
		},
		Suppressions: []Suppression{{
			ID:           "sup-1",
			SourceRuleID: "authority",
			TargetRuleID: "temporary",
		}},
		Exceptions: []Exception{{
			ID:            "incident-window",
			SuppressionID: "sup-1",
			StartsAt:      timePtr("2026-12-01T00:00:00Z"),
			ExpiresAt:     timePtr("2026-12-10T00:00:00Z"),
		}},
	})

	active := engine.EvaluateAt(matchEvent("alert"), timePtr("2026-12-05T00:00:00Z").UTC())
	if active.PrimaryRule == nil || active.PrimaryRule.RuleID != "temporary" {
		t.Fatalf("active exception primary = %+v, want temporary", active.PrimaryRule)
	}
	if len(active.Exceptions) != 1 || active.Exceptions[0].Action != "disable_suppression" {
		t.Errorf("applied exceptions = %+v, want disable_suppression", active.Exceptions)
	}

	expired := engine.EvaluateAt(matchEvent("alert"), timePtr("2026-12-10T00:00:00Z").UTC())
	if expired.PrimaryRule == nil || expired.PrimaryRule.RuleID != "authority" {
		t.Fatalf("expired exception primary = %+v, want authority", expired.PrimaryRule)
	}
	if len(expired.Exceptions) != 0 {
		t.Errorf("expired exceptions = %+v, want none", expired.Exceptions)
	}
}

func TestPriorityOverrideExceptionExpires(t *testing.T) {
	engine := mustEngine(t, Config{
		Packages: []Package{{ID: "pkg", DefaultPriority: 100}},
		Rules: []Rule{
			{ID: "normal", PackageID: "pkg", Pattern: "alert", Priority: intPtr(500)},
			{ID: "temporary", PackageID: "pkg", Pattern: "alert"},
		},
		Exceptions: []Exception{{
			ID:        "priority-window",
			RuleID:    "temporary",
			Priority:  intPtr(800),
			StartsAt:  timePtr("2026-12-01T00:00:00Z"),
			ExpiresAt: timePtr("2026-12-10T00:00:00Z"),
		}},
	})

	active := engine.EvaluateAt(matchEvent("alert"), timePtr("2026-12-05T00:00:00Z").UTC())
	if active.PrimaryRule == nil || active.PrimaryRule.RuleID != "temporary" {
		t.Fatalf("active override primary = %+v, want temporary", active.PrimaryRule)
	}
	if active.PrimaryRule.Priority != 800 || active.PrimaryRule.PriorityFrom != PriorityException {
		t.Errorf("active override = %d/%s, want 800/%s",
			active.PrimaryRule.Priority, active.PrimaryRule.PriorityFrom, PriorityException)
	}

	expired := engine.EvaluateAt(matchEvent("alert"), timePtr("2026-12-10T00:00:00Z").UTC())
	if expired.PrimaryRule == nil || expired.PrimaryRule.RuleID != "normal" {
		t.Fatalf("expired override primary = %+v, want normal", expired.PrimaryRule)
	}
	if expired.PrimaryRule.Priority != 500 || expired.PrimaryRule.PriorityFrom != PriorityRuleOverride {
		t.Errorf("expired override primary = %d/%s, want 500/%s",
			expired.PrimaryRule.Priority, expired.PrimaryRule.PriorityFrom, PriorityRuleOverride)
	}
}

func TestExactlyExpiredSuppressionIsInactive(t *testing.T) {
	engine := mustEngine(t, Config{
		Packages: []Package{{ID: "pkg", DefaultPriority: 100}},
		Rules: []Rule{
			{ID: "source", PackageID: "pkg", Pattern: "x"},
			{ID: "target", PackageID: "pkg", Pattern: "x", Priority: intPtr(50)},
		},
		Suppressions: []Suppression{{
			SourceRuleID: "source",
			TargetRuleID: "target",
			ExpiresAt:    timePtr("2026-12-10T00:00:00Z"),
		}},
	})
	result := engine.EvaluateAt(matchEvent("x"), timePtr("2026-12-10T00:00:00Z").UTC())
	if result.PrimaryRule == nil || result.PrimaryRule.RuleID != "source" {
		t.Fatalf("primary = %+v, want source (100 beats target 50)", result.PrimaryRule)
	}
	if len(result.Suppressed) != 1 || result.Suppressed[0].Reason != "lower_priority" {
		t.Errorf("suppressed = %+v, want target suppressed by priority only", result.Suppressed)
	}
}

func TestNestedFieldMatching(t *testing.T) {
	engine := mustEngine(t, Config{
		Packages: []Package{{ID: "pkg", DefaultPriority: 10}},
		Rules: []Rule{{
			ID:        "email",
			PackageID: "pkg",
			Field:     "user.email",
			Pattern:   `@example\.com$`,
		}},
	})
	event := Event{ID: "evt", Fields: map[string]any{
		"user": map[string]any{"email": "alice@example.com"},
	}}
	result := engine.EvaluateAt(event, timePtr("2026-12-01T00:00:00Z").UTC())
	if result.PrimaryRule == nil || result.PrimaryRule.RuleID != "email" {
		t.Fatalf("primary = %+v, want email", result.PrimaryRule)
	}
}

func TestValidationRejectsUnknownReferences(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
	}{
		{
			name: "unknown package",
			cfg:  Config{Rules: []Rule{{ID: "r", PackageID: "missing", Pattern: "x"}}},
		},
		{
			name: "invalid regexp",
			cfg: Config{
				Packages: []Package{{ID: "pkg"}},
				Rules:    []Rule{{ID: "r", PackageID: "pkg", Pattern: "["}},
			},
		},
		{
			name: "unknown suppression target",
			cfg: Config{
				Packages: []Package{{ID: "pkg"}},
				Rules:    []Rule{{ID: "r", PackageID: "pkg", Pattern: "x"}},
				Suppressions: []Suppression{{
					SourceRuleID: "r",
					TargetRuleID: "missing",
				}},
			},
		},
		{
			name: "exception without action",
			cfg: Config{
				Packages:   []Package{{ID: "pkg"}},
				Rules:      []Rule{{ID: "r", PackageID: "pkg", Pattern: "x"}},
				Exceptions: []Exception{{ID: "exc", RuleID: "r"}},
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := NewEngine(test.cfg); err == nil {
				t.Fatal("NewEngine() error = nil, want validation error")
			}
		})
	}
}

func TestCycleIsReportedAndStillHasPrimary(t *testing.T) {
	engine := mustEngine(t, Config{
		Packages: []Package{{ID: "pkg"}},
		Rules: []Rule{
			{ID: "a", PackageID: "pkg", Pattern: "x", Priority: intPtr(20)},
			{ID: "b", PackageID: "pkg", Pattern: "x", Priority: intPtr(10)},
		},
		Suppressions: []Suppression{
			{SourceRuleID: "a", TargetRuleID: "b"},
			{SourceRuleID: "b", TargetRuleID: "a"},
		},
	})
	result := engine.EvaluateAt(matchEvent("x"), timePtr("2026-12-01T00:00:00Z").UTC())
	if !result.CycleDetected {
		t.Error("CycleDetected = false, want true")
	}
	if result.PrimaryRule == nil || result.PrimaryRule.RuleID != "a" {
		t.Fatalf("primary = %+v, want a", result.PrimaryRule)
	}
}
