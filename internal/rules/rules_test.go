package rules

import (
	"strings"
	"testing"
)

func TestLoadAndApply(t *testing.T) {
	set, err := Load("../../testdata/rules/rules_v1.json")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if set.Version != "rules-2026.12.01" {
		t.Fatalf("version = %q", set.Version)
	}
	if len(set.RuleIDs()) != 3 {
		t.Fatalf("rule ids = %v", set.RuleIDs())
	}
	if set.SourceHash() == "" || len(set.SourceHash()) != 64 {
		t.Fatalf("source hash = %q", set.SourceHash())
	}

	line := "call 13812345678 or mail a@example.com card 6222021234567890123"
	got := set.Apply(line)
	for _, want := range []string{"[PHONE]", "[EMAIL]", "[CARD]"} {
		if !strings.Contains(got, want) {
			t.Fatalf("Apply(%q) = %q, missing %s", line, got, want)
		}
	}
	if strings.Contains(got, "13812345678") || strings.Contains(got, "a@example.com") {
		t.Fatalf("sensitive text leaked: %q", got)
	}
}

func TestShouldSkip(t *testing.T) {
	set, err := Load("../../testdata/rules/rules_v1.json")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !set.ShouldSkip("") {
		t.Fatal("blank line should be skipped")
	}
	if !set.ShouldSkip("# raw token: secret") {
		t.Fatal("comment line should be skipped")
	}
	if set.ShouldSkip("2026 normal line") {
		t.Fatal("normal line should not be skipped")
	}
}

func TestLoadRejectsInvalid(t *testing.T) {
	if _, err := Load("../../testdata/rules/does-not-exist.json"); err == nil {
		t.Fatal("missing file must error")
	}
}
