package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"example.com/detection-rule-orchestration/migrate"
)

func TestRunWritesReportAndRules(t *testing.T) {
	dir := t.TempDir()
	inputPath := filepath.Join(dir, "legacy.json")
	reportPath := filepath.Join(dir, "report.json")
	rulesPath := filepath.Join(dir, "rules.json")

	input := `{
	  "rules": [
	    {
	      "id": "ok",
	      "severity": "high",
	      "logic": "all",
	      "filters": [{ "field": "source", "operator": "eq", "value": "external" }]
	    },
	    {
	      "id": "manual",
	      "severity": "low",
	      "logic": "all",
	      "filters": [{ "field": "score", "operator": "gt", "value": "1" }]
	    }
	  ]
	}`
	if err := os.WriteFile(inputPath, []byte(input), 0o600); err != nil {
		t.Fatalf("write input: %v", err)
	}

	if err := run([]string{
		"-in", inputPath,
		"-report", reportPath,
		"-out", rulesPath,
	}); err != nil {
		t.Fatalf("run migrator: %v", err)
	}

	var report migrate.Report
	data, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	if report.Summary.Migrated != 1 || report.Summary.Manual != 1 {
		t.Fatalf("unexpected summary: %+v", report.Summary)
	}

	var rules []migrate.Rule
	data, err = os.ReadFile(rulesPath)
	if err != nil {
		t.Fatalf("read rules: %v", err)
	}
	if err := json.Unmarshal(data, &rules); err != nil {
		t.Fatalf("decode rules: %v", err)
	}
	if len(rules) != 1 || rules[0].ID != "ok" {
		t.Fatalf("unexpected migrated rules: %+v", rules)
	}
}

func TestRunRequiresInput(t *testing.T) {
	if err := run(nil); err == nil {
		t.Fatal("missing -in should fail")
	}
}
