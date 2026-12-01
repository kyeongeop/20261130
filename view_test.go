package ruleexplain

import (
	"encoding/json"
	"testing"
)

func TestBuildViewRedactsUnauthorizedSamples(t *testing.T) {
	rules := loadRules(t, "testdata/rules_v1.json")
	event := findEvent(t, loadEvents(t, "testdata/events.json"), "evt-1001")
	alert, matched, err := Evaluate(event, findRule(t, rules, "credential-leak"))
	if err != nil || !matched {
		t.Fatalf("evaluate fixture: matched=%t err=%v", matched, err)
	}

	view := BuildView(alert, loadScope(t, "testdata/viewer_scope.json"))
	if view.FinalPriority != 80 {
		t.Fatalf("unexpected final priority: %d", view.FinalPriority)
	}
	if view.RuleVersion != "2026.11.30-1" {
		t.Fatalf("unexpected rule version: %s", view.RuleVersion)
	}
	if len(view.Conditions) != 4 {
		t.Fatalf("expected 4 visible conditions, got %d", len(view.Conditions))
	}

	department := view.Conditions[2]
	if department.Field != "department" {
		t.Fatalf("expected department condition, got %s", department.Field)
	}
	if department.Comparison != `starts with "fin"` {
		t.Fatalf("comparison must remain visible, got %s", department.Comparison)
	}
	if department.Sample != "" || !department.Restricted {
		t.Fatalf("unauthorized sample must be withheld: %#v", department)
	}
	if view.Conditions[0].Sample != "external" || view.Conditions[0].Restricted {
		t.Fatalf("authorized source sample was not visible: %#v", view.Conditions[0])
	}

	serialized, err := json.Marshal(view)
	if err != nil {
		t.Fatalf("marshal view: %v", err)
	}
	payload := string(serialized)
	requireNotContains(t, payload, "finance-payments")
	requireNotContains(t, payload, "private HR note")
	requireNotContains(t, payload, "alice@example.test")
}

func TestBuildViewUsesSecureEmptyScopeAndWildcard(t *testing.T) {
	alert := Alert{
		ID:      "alert-1",
		EventID: "event-1",
		Explanation: Explanation{
			RuleID:        "rule-1",
			RuleVersion:   "v1",
			FinalPriority: 50,
			Conditions: []ConditionExplanation{
				{Field: "content", Comparison: `equals "x"`, Matched: true, Sample: "secret-x"},
			},
		},
	}

	empty := BuildView(alert, Scope{})
	if empty.Conditions[0].Sample != "" || !empty.Conditions[0].Restricted {
		t.Fatalf("empty scope must hide all samples: %#v", empty.Conditions[0])
	}

	wildcard := BuildView(alert, Scope{Fields: []string{"*"}})
	if wildcard.Conditions[0].Sample != "secret-x" || wildcard.Conditions[0].Restricted {
		t.Fatalf("wildcard scope must expose samples: %#v", wildcard.Conditions[0])
	}

	prefix := BuildView(alert, Scope{Fields: []string{"cont*"}})
	if prefix.Conditions[0].Sample != "secret-x" || prefix.Conditions[0].Restricted {
		t.Fatalf("prefix scope must expose matching fields: %#v", prefix.Conditions[0])
	}
}
