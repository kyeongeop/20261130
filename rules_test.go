package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testRules(t *testing.T) []*Rule {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "rules.json")
	content := `[
	  {"name":"phone","pattern":"1[3-9]\\d{9}","replacement":"[PHONE]"},
	  {"name":"email","pattern":"[\\w.]+@[\\w.]+","replacement":"[EMAIL]"}
	]`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	rules, err := LoadRules(path)
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

func TestMaskLineHitsAndCounts(t *testing.T) {
	rules := testRules(t)
	out, hits := MaskLine("call 13812345678 or 13900001111, mail a@b.com", rules)
	if strings.Contains(out, "13812345678") || strings.Contains(out, "a@b.com") {
		t.Fatalf("sensitive data not masked: %q", out)
	}
	if len(hits) != 2 {
		t.Fatalf("want 2 rule hits, got %v", hits)
	}
	if hits[0].Rule != "phone" || hits[0].Count != 2 {
		t.Fatalf("unexpected phone hit: %+v", hits[0])
	}
	if hits[1].Rule != "email" || hits[1].Count != 1 {
		t.Fatalf("unexpected email hit: %+v", hits[1])
	}
}

func TestMaskLineNoHit(t *testing.T) {
	rules := testRules(t)
	out, hits := MaskLine("nothing sensitive here", rules)
	if out != "nothing sensitive here" || len(hits) != 0 {
		t.Fatalf("got %q %v", out, hits)
	}
}

func TestLoadRulesInvalidRegex(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(path, []byte(`[{"name":"x","pattern":"("}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRules(path); err == nil {
		t.Fatal("expected error for invalid regex")
	}
}

func TestLoadRulesMissingFile(t *testing.T) {
	if _, err := LoadRules(filepath.Join(t.TempDir(), "nope.json")); err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestMaskStream(t *testing.T) {
	rules := testRules(t)
	var sb strings.Builder
	err := maskStream(&sb, strings.NewReader("phone 13812345678\nclean line\n"), rules)
	if err != nil {
		t.Fatal(err)
	}
	got := sb.String()
	if !strings.Contains(got, "[PHONE]") || strings.Contains(got, "13812345678") {
		t.Fatalf("unexpected masked output: %q", got)
	}
	if !strings.HasSuffix(got, "clean line\n") {
		t.Fatalf("line structure broken: %q", got)
	}
}
