package ruleexplain

import (
	"encoding/json"
	"os"
	"testing"
)

func readJSON(t *testing.T, path string, target any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture %s: %v", path, err)
	}
	if err := json.Unmarshal(data, target); err != nil {
		t.Fatalf("decode fixture %s: %v", path, err)
	}
}

func loadRules(t *testing.T, path string) []Rule {
	t.Helper()
	var rules []Rule
	readJSON(t, path, &rules)
	return rules
}

func loadEvents(t *testing.T, path string) []Event {
	t.Helper()
	var events []Event
	readJSON(t, path, &events)
	return events
}

func loadScope(t *testing.T, path string) Scope {
	t.Helper()
	var scope Scope
	readJSON(t, path, &scope)
	return scope
}

func findEvent(t *testing.T, events []Event, id string) Event {
	t.Helper()
	for _, event := range events {
		if event.ID == id {
			return event
		}
	}
	t.Fatalf("event fixture %s not found", id)
	return Event{}
}

func findRule(t *testing.T, rules []Rule, id string) Rule {
	t.Helper()
	for _, rule := range rules {
		if rule.ID == id {
			return rule
		}
	}
	t.Fatalf("rule fixture %s not found", id)
	return Rule{}
}

func requireContains(t *testing.T, value, part string) {
	t.Helper()
	if containsAt(value, part) < 0 {
		t.Fatalf("expected %q to contain %q", value, part)
	}
}

func requireNotContains(t *testing.T, value, part string) {
	t.Helper()
	if containsAt(value, part) >= 0 {
		t.Fatalf("expected %q not to contain %q", value, part)
	}
}

func requireEqual(t *testing.T, actual, expected string) {
	t.Helper()
	if actual != expected {
		t.Fatalf("expected %q, got %q", expected, actual)
	}
}
