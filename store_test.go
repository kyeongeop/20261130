package ruleexplain

import (
	"os"
	"testing"
)

func TestAlertStorePreservesOldExplanationAfterRuleUpdate(t *testing.T) {
	events := loadEvents(t, "testdata/events.json")
	rulesV1 := loadRules(t, "testdata/rules_v1.json")
	rulesV2 := loadRules(t, "testdata/rules_v2.json")

	oldAlert, matched, err := Evaluate(
		findEvent(t, events, "evt-1001"),
		findRule(t, rulesV1, "credential-leak"),
	)
	if err != nil || !matched {
		t.Fatalf("evaluate v1 fixture: matched=%t err=%v", matched, err)
	}

	store := NewAlertStore(t.TempDir() + "/alerts.json")
	if err := store.Append(oldAlert); err != nil {
		t.Fatalf("append old alert: %v", err)
	}

	// Deploying v2 does not rewrite the stored alert, even though the same
	// event no longer matches the new condition.
	_, matchedV2, err := Evaluate(
		findEvent(t, events, "evt-1001"),
		findRule(t, rulesV2, "credential-leak"),
	)
	if err != nil {
		t.Fatalf("evaluate v2 fixture: %v", err)
	}
	if matchedV2 {
		t.Fatal("evt-1001 should not match the token-only v2 rule")
	}

	newAlert, matchedV2, err := Evaluate(
		findEvent(t, events, "evt-1002"),
		findRule(t, rulesV2, "credential-leak"),
	)
	if err != nil || !matchedV2 {
		t.Fatalf("evaluate v2 event: matched=%t err=%v", matchedV2, err)
	}
	if err := store.Append(newAlert); err != nil {
		t.Fatalf("append new alert: %v", err)
	}

	alerts, err := store.Load()
	if err != nil {
		t.Fatalf("load alert history: %v", err)
	}
	if len(alerts) != 2 {
		t.Fatalf("expected two history entries, got %d", len(alerts))
	}
	if alerts[0].ID != oldAlert.ID {
		t.Fatalf("old alert was overwritten: %s", alerts[0].ID)
	}
	if alerts[0].Explanation.RuleVersion != "2026.11.30-1" {
		t.Fatalf("old rule version lost: %s", alerts[0].Explanation.RuleVersion)
	}
	if alerts[0].Explanation.FinalPriority != 80 {
		t.Fatalf("old priority lost: %d", alerts[0].Explanation.FinalPriority)
	}
	requireEqual(t, alerts[0].Explanation.Conditions[1].Comparison, `matches /(?i)(password|secret)\s*[:=]\s*\S+/`)

	oldView := BuildView(alerts[0], loadScope(t, "testdata/viewer_scope.json"))
	if oldView.RuleVersion != "2026.11.30-1" || oldView.FinalPriority != 80 {
		t.Fatalf("rendered view changed with rule update: %#v", oldView)
	}
	requireEqual(t, oldView.Conditions[1].Comparison, `matches /(?i)(password|secret)\s*[:=]\s*\S+/`)

	if err := store.Append(oldAlert); err == nil {
		t.Fatal("expected duplicate alert to be rejected")
	}
	info, err := os.Stat(store.Path)
	if err != nil {
		t.Fatalf("stat alert history: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("alert history permissions are too broad: %o", info.Mode().Perm())
	}
}
