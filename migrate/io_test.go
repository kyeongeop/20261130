package migrate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteReportAndRulesAreStable(t *testing.T) {
	rules := []LegacyRule{
		{
			ID:       "ok-rule",
			Severity: "high",
			Logic:    "all",
			Filters: []LegacyFilter{
				{Field: "source", Operator: "eq", Value: "external"},
			},
		},
		{
			ID:       "manual-rule",
			Severity: "high",
			Logic:    "all",
			Filters: []LegacyFilter{
				{Field: "score", Operator: "gt", Value: "10"},
			},
		},
	}
	report := Migrate(rules)

	dir := t.TempDir()
	reportPath := filepath.Join(dir, "report.json")
	rulesPath := filepath.Join(dir, "rules.json")

	if err := WriteReport(reportPath, report); err != nil {
		t.Fatalf("write report: %v", err)
	}
	if err := WriteRules(rulesPath, report.Migrated); err != nil {
		t.Fatalf("write rules: %v", err)
	}

	first, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	if err := WriteReport(reportPath, report); err != nil {
		t.Fatalf("rewrite report: %v", err)
	}
	second, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("read rewritten report: %v", err)
	}
	if string(first) != string(second) {
		t.Fatal("report file content differs across rewrites")
	}

	var decoded Report
	if err := json.Unmarshal(first, &decoded); err != nil {
		t.Fatalf("decoded report is not valid JSON: %v", err)
	}
	if decoded.Summary.Migrated != 1 || decoded.Summary.Manual != 1 {
		t.Fatalf("unexpected decoded summary: %+v", decoded.Summary)
	}

	var platformRules []Rule
	data, err := os.ReadFile(rulesPath)
	if err != nil {
		t.Fatalf("read rules: %v", err)
	}
	if err := json.Unmarshal(data, &platformRules); err != nil {
		t.Fatalf("decoded rules are not valid JSON: %v", err)
	}
	if len(platformRules) != 1 || platformRules[0].ID != "ok-rule" {
		t.Fatalf("unexpected platform rules: %+v", platformRules)
	}

	if _, err := os.Stat(reportPath + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("temporary report file should be removed after atomic write")
	}
}

func TestDecodeLegacyRulesAcceptsArrayAndEnvelope(t *testing.T) {
	fromArray, err := DecodeLegacyRules([]byte(`[{"id":"r1","severity":"low","filters":[]}]`))
	if err != nil {
		t.Fatalf("decode array: %v", err)
	}
	fromEnvelope, err := DecodeLegacyRules([]byte(`{"rules":[{"id":"r1","severity":"low","filters":[]}]}`))
	if err != nil {
		t.Fatalf("decode envelope: %v", err)
	}
	if len(fromArray) != 1 || len(fromEnvelope) != 1 || fromArray[0].ID != fromEnvelope[0].ID {
		t.Fatal("both payload shapes should decode to the same rule")
	}

	if _, err := DecodeLegacyRules([]byte(`{bad json`)); err == nil {
		t.Fatal("malformed JSON should return an error")
	}
	if _, err := DecodeLegacyRules(nil); err == nil {
		t.Fatal("empty payload should return an error")
	}
}

func TestMigrateFileMissingPath(t *testing.T) {
	if _, err := MigrateFile(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Fatal("missing legacy file should return an error")
	}
}
