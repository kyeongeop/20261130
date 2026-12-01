package detectionrules

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestJSONFilePersistsVersionsAndHistory(t *testing.T) {
	service, path := newTestService(t)
	rule, _ := createRule(t, service)
	rule = moveToFormal(t, service, rule)

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat() error = %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("state permissions = %o, want 600", mode)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	var state State
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if err := validateState(state); err != nil {
		t.Fatalf("persisted state is invalid: %v", err)
	}
	if len(state.Rules) != 1 || state.Rules[0].CurrentVersion != 1 {
		t.Fatalf("persisted rules = %+v", state.Rules)
	}
	if got := state.Rules[0].Versions[0].Status; got != StatusFormal {
		t.Fatalf("persisted status = %q, want %q", got, StatusFormal)
	}
	if got := len(state.Rules[0].Versions[0].Transitions); got != 5 {
		t.Fatalf("persisted history length = %d, want 5", got)
	}

	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatalf("ReadDir() error = %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "rules.json" {
		t.Fatalf("state directory entries = %v, want only rules.json", entries)
	}

	reloaded, err := Open(path)
	if err != nil {
		t.Fatalf("reopen service error = %v", err)
	}
	loadedRule, err := reloaded.GetRule(rule.ID)
	if err != nil {
		t.Fatalf("GetRule() error = %v", err)
	}
	if loadedRule.Versions[0].Pattern != rule.Versions[0].Pattern {
		t.Fatalf("reloaded pattern = %q, want %q",
			loadedRule.Versions[0].Pattern, rule.Versions[0].Pattern)
	}
	if loadedRule.Versions[0].Status != StatusFormal {
		t.Fatalf("reloaded status = %q, want %q",
			loadedRule.Versions[0].Status, StatusFormal)
	}

	next, err := reloaded.CreateDraft(
		testActor("erin", RoleEditor),
		RuleInput{Name: "another rule", Pattern: "another"},
	)
	if err != nil {
		t.Fatalf("CreateDraft() after reload error = %v", err)
	}
	if next.ID != "rule-0002" {
		t.Fatalf("next rule id = %q, want rule-0002", next.ID)
	}
}

func TestCorruptStateFileIsRejected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rules.json")
	if err := os.WriteFile(path, []byte(`{"schema_version":1`), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("Open() accepted malformed JSON")
	}
}
