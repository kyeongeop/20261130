package ruleexplain

import (
	"encoding/json"
	"testing"
)

func TestEvaluateCreatesAlertTimeSnapshot(t *testing.T) {
	rules := loadRules(t, "testdata/rules_v1.json")
	event := findEvent(t, loadEvents(t, "testdata/events.json"), "evt-1001")
	rule := findRule(t, rules, "credential-leak")

	alert, matched, err := Evaluate(event, rule)
	if err != nil {
		t.Fatalf("evaluate rule: %v", err)
	}
	if !matched {
		t.Fatal("expected credential-leak rule to match")
	}
	if alert.ID != "evt-1001:credential-leak:2026.11.30-1" {
		t.Fatalf("unexpected alert id: %s", alert.ID)
	}
	if alert.Explanation.RuleVersion != "2026.11.30-1" {
		t.Fatalf("unexpected rule version: %s", alert.Explanation.RuleVersion)
	}
	if alert.Explanation.FinalPriority != 80 {
		t.Fatalf("unexpected final priority: %d", alert.Explanation.FinalPriority)
	}
	if len(alert.Explanation.Conditions) != 4 {
		t.Fatalf("expected 4 condition explanations, got %d", len(alert.Explanation.Conditions))
	}

	assertCondition(t, alert.Explanation.Conditions[0], "source", `equals "external"`, true, "external")
	assertCondition(t, alert.Explanation.Conditions[1], "content", `matches /(?i)(password|secret)\s*[:=]\s*\S+/`, true, "hunter2")
	assertCondition(t, alert.Explanation.Conditions[2], "department", `starts with "fin"`, true, "finance-payments")
	assertCondition(t, alert.Explanation.Conditions[3], "ticket_tag", `contains "P1"`, true, "P1")

	serialized, err := json.Marshal(alert)
	if err != nil {
		t.Fatalf("marshal alert: %v", err)
	}
	payload := string(serialized)
	requireNotContains(t, payload, "private HR note")
	requireNotContains(t, payload, "alice@example.test")
}

func TestEvaluateAnyModeRecordsNonMatchingConditions(t *testing.T) {
	rules := loadRules(t, "testdata/rules_v1.json")
	event := findEvent(t, loadEvents(t, "testdata/events.json"), "evt-1001")
	rule := findRule(t, rules, "internal-note")

	alert, matched, err := Evaluate(event, rule)
	if err != nil {
		t.Fatalf("evaluate rule: %v", err)
	}
	if !matched {
		t.Fatal("expected any-mode rule to match through the exists condition")
	}
	if len(alert.Explanation.Conditions) != 2 {
		t.Fatalf("expected both conditions in the snapshot, got %d", len(alert.Explanation.Conditions))
	}
	first := alert.Explanation.Conditions[0]
	if first.Field != "employee_note" || first.Matched {
		t.Fatalf("expected employee_note to be recorded as not matched: %#v", first)
	}
	if !alert.Explanation.Conditions[1].Matched {
		t.Fatal("expected source exists condition to match")
	}
}

func TestEvaluateRejectsInvalidRegex(t *testing.T) {
	_, matched, err := Evaluate(Event{ID: "evt", Fields: map[string]string{"content": "abc"}}, Rule{
		ID:       "broken-rule",
		Version:  "1",
		Priority: 10,
		Conditions: []Condition{
			{Field: "content", Operator: "regexp", Value: "("},
		},
	})
	if err == nil {
		t.Fatal("expected invalid regex error")
	}
	if matched {
		t.Fatal("invalid rule must not produce a match")
	}
}

func assertCondition(t *testing.T, condition ConditionExplanation, field, comparison string, matched bool, samplePart string) {
	t.Helper()
	if condition.Field != field {
		t.Fatalf("expected field %s, got %s", field, condition.Field)
	}
	if condition.Comparison != comparison {
		t.Fatalf("expected comparison %s, got %s", comparison, condition.Comparison)
	}
	if condition.Matched != matched {
		t.Fatalf("expected matched=%t for %s", matched, field)
	}
	requireContains(t, condition.Sample, samplePart)
}
