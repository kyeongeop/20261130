package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"detection-rules/rules"
)

func runCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	err := run(args, &stdout, &stderr)
	if err != nil {
		t.Logf("stderr: %s", stderr.String())
	}
	return stdout.String(), err
}

func TestValidateDemoConfig(t *testing.T) {
	out, err := runCLI(t, "validate", "-config", "../../data/rules.json")
	if err != nil {
		t.Fatalf("run validate error = %v", err)
	}
	if !strings.Contains(out, "6 rules") || !strings.Contains(out, "2 suppressions") {
		t.Errorf("validate output = %q", out)
	}
}

func TestConflictsViewShowsPrimaryAndSuppressed(t *testing.T) {
	out, err := runCLI(t, "conflicts",
		"-config", "../../data/rules.json",
		"-events", "../../data/events.json")
	if err != nil {
		t.Fatalf("run conflicts error = %v", err)
	}
	var got conflictOutput
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("decode conflicts output: %v\n%s", err, out)
	}
	if got.Count != 3 || len(got.Conflicts) != 3 {
		t.Fatalf("conflict count = %d/%d, want 3", got.Count, len(got.Conflicts))
	}
	first := got.Conflicts[0]
	if first.PrimaryRule == nil || first.PrimaryRule.RuleID != "payments.cashout-burst" {
		t.Fatalf("first primary = %+v", first.PrimaryRule)
	}
	if len(first.Suppressed) != 2 {
		t.Fatalf("first suppressed = %+v, want 2", first.Suppressed)
	}
}

func TestInlineEventHonorsEvaluationTime(t *testing.T) {
	event := `{"id":"inline","message":"repeat refund abuse with manual refund review"}`
	out, err := runCLI(t, "evaluate",
		"-config", "../../data/rules.json",
		"-event", event,
		"-at", "2026-12-05T00:00:00Z")
	if err != nil {
		t.Fatalf("run evaluate error = %v", err)
	}
	var got evaluationOutput
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("decode evaluate output: %v\n%s", err, out)
	}
	if len(got.Results) != 1 {
		t.Fatalf("len(results) = %d, want 1", len(got.Results))
	}
	result := got.Results[0]
	if result.PrimaryRule == nil || result.PrimaryRule.RuleID != "payments.refund-manual" {
		t.Fatalf("primary = %+v, want payments.refund-manual", result.PrimaryRule)
	}
	if result.PrimaryRule.PriorityFrom != rules.PriorityException {
		t.Errorf("priority source = %s, want %s", result.PrimaryRule.PriorityFrom, rules.PriorityException)
	}
}

func TestTextConflictView(t *testing.T) {
	out, err := runCLI(t, "conflicts",
		"-config", "../../data/rules.json",
		"-events", "../../data/events.json",
		"-format", "text")
	if err != nil {
		t.Fatalf("run conflicts error = %v", err)
	}
	for _, want := range []string{"primary:", "suppressed:", "explicit_suppression", "exception_override"} {
		if !strings.Contains(out, want) {
			t.Errorf("text output missing %q:\n%s", want, out)
		}
	}
}
