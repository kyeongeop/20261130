package desensitize

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportKeepsRuleSemanticsAndReportsActions(t *testing.T) {
	policy := Policy{
		FieldReplacements: []FieldReplacement{
			{ID: "email", Path: "actor.email", Replacement: "[EMAIL]"},
		},
		TokenMasks: []TokenMask{
			{ID: "token", Path: "auth.token", KeepPrefix: 3, KeepSuffix: 2},
		},
	}
	expected := true
	samples := []Sample{{
		ID:       "sample-1",
		RuleID:   "login-failure",
		Expected: &expected,
		Data: map[string]any{
			"actor": map[string]any{"email": "alice@corp.example"},
			"auth":  map[string]any{"token": "tok_live_abcdef"},
			"event": map[string]any{"message": "login failed"},
		},
	}}
	rules := []Rule{{
		ID: "login-failure",
		Matchers: []Matcher{
			{Path: "event.message", Op: "contains", Value: "login failed"},
		},
	}}
	result, err := Export(policy, samples, rules)
	if err != nil {
		t.Fatal(err)
	}
	if result.Report.Status != StatusPassed {
		t.Fatalf("unexpected status: %#v", result.Report)
	}
	if result.Report.SemanticsChanged {
		t.Fatalf("unexpected semantic change flag: %#v", result.Report)
	}
	if result.Report.Summary.FieldReplacements != 1 {
		t.Fatalf("unexpected summary: %#v", result.Report.Summary)
	}
	if result.Report.Summary.TokensMasked != 1 || result.Report.Summary.RulesTested != 1 {
		t.Fatalf("unexpected summary: %#v", result.Report.Summary)
	}
	if len(result.Samples) != 1 {
		t.Fatalf("unexpected samples: %#v", result.Samples)
	}
	encoded, err := json.Marshal(result.Report)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"alice@corp.example", "tok_live_abcdef"} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("report leaked %q: %s", secret, encoded)
		}
	}
}

func TestExportFlagsSemanticChange(t *testing.T) {
	policy := Policy{
		FieldReplacements: []FieldReplacement{
			{ID: "drop-message", Path: "event.message", Replacement: "[MESSAGE]"},
		},
	}
	expected := true
	result, err := Export(policy, []Sample{{
		ID:       "sample-1",
		RuleID:   "login-failure",
		Expected: &expected,
		Data:     map[string]any{"event": map[string]any{"message": "login failed"}},
	}}, []Rule{{
		ID:       "login-failure",
		Matchers: []Matcher{{Path: "event.message", Op: "contains", Value: "login failed"}},
	}})
	if !errors.Is(err, ErrSemanticChanged) {
		t.Fatalf("expected ErrSemanticChanged, got %v", err)
	}
	if result == nil || result.Report.Status != StatusFailed {
		t.Fatalf("unexpected result: %#v", result)
	}
	if result.Report.Summary.SemanticChanges != 1 || !result.Report.Samples[0].SemanticsChanged {
		t.Fatalf("semantic change was not reported: %#v", result.Report)
	}
	if !result.Report.SemanticsChanged || !strings.Contains(result.Report.Message, "语义已变化") {
		t.Fatalf("top-level semantic change was not reported: %#v", result.Report)
	}
	report := result.Report.Samples[0]
	if report.Status != StatusFailed || len(report.RuleTests) != 1 {
		t.Fatalf("unexpected sample report: %#v", report)
	}
	if !strings.Contains(report.Message, "语义已变化") {
		t.Fatalf("missing semantic change message: %q", report.Message)
	}
	if report.RuleTests[0].Before != true || report.RuleTests[0].After != false {
		t.Fatalf("unexpected rule test: %#v", report.RuleTests[0])
	}
}

func TestExportExpectedMismatchIsAlsoFailure(t *testing.T) {
	expected := true
	result, err := Export(Policy{}, []Sample{{
		ID:       "sample-1",
		RuleID:   "rule",
		Expected: &expected,
		Data:     map[string]any{"event": map[string]any{"message": "safe"}},
	}}, []Rule{{
		ID:       "rule",
		Matchers: []Matcher{{Path: "event.message", Op: "contains", Value: "login"}},
	}})
	if !errors.Is(err, ErrSemanticChanged) {
		t.Fatalf("expected ErrSemanticChanged, got %v", err)
	}
	if result.Report.Summary.Failed != 1 {
		t.Fatalf("expected failure: %#v", result.Report)
	}
	if !strings.Contains(result.Report.Samples[0].Message, "原始样本与预期不符") {
		t.Fatalf("unexpected message: %q", result.Report.Samples[0].Message)
	}
}

func TestExportRequiresRuleWhenExpectedPresent(t *testing.T) {
	expected := true
	result, err := Export(Policy{}, []Sample{{
		ID:       "sample-1",
		Expected: &expected,
		Data:     map[string]any{"message": "login failed"},
	}}, nil)
	if !errors.Is(err, ErrSemanticChanged) {
		t.Fatalf("expected ErrSemanticChanged, got %v", err)
	}
	if result.Report.Status != StatusFailed || result.Report.Summary.RulesTested != 0 {
		t.Fatalf("unexpected result: %#v", result.Report)
	}
}

func TestExportWithoutExpectedComparesBeforeAndAfter(t *testing.T) {
	result, err := Export(Policy{}, []Sample{{
		ID:     "sample-1",
		RuleID: "rule",
		Data:   map[string]any{"event": map[string]any{"message": "login failed"}},
	}}, []Rule{{
		ID:       "rule",
		Matchers: []Matcher{{Path: "event.message", Op: "contains", Value: "login failed"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	test := result.Report.Samples[0].RuleTests[0]
	if test.Expected != nil || !test.Passed || test.Before != true || test.After != true {
		t.Fatalf("unexpected rule test: %#v", test)
	}
}

func TestExportFilesWritesOutputAndReport(t *testing.T) {
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "policy.json")
	inputPath := filepath.Join(dir, "samples.json")
	outputPath := filepath.Join(dir, "out", "shared.json")
	reportPath := filepath.Join(dir, "out", "report.json")
	writeTestFile(t, policyPath, `{
		"field_replacements": [
			{"id": "email", "path": "actor.email", "replacement": "[EMAIL]"}
		],
		"token_masks": [
			{"id": "token", "path": "auth.token", "keep_prefix": 2, "keep_suffix": 2}
		]
	}`)
	writeTestFile(t, inputPath, `{
		"rules": [{"id": "r", "matchers": [{"path": "event.message", "op": "contains", "value": "login"}]}],
		"samples": [{
			"id": "s1",
			"rule_id": "r",
			"expected_match": true,
			"data": {
				"actor": {"email": "alice@corp.example"},
				"auth": {"token": "tok_secret"},
				"event": {"message": "login failed"}
			}
		}]
	}`)
	result, err := ExportFiles(FileOptions{
		PolicyPath: policyPath,
		InputPath:  inputPath,
		OutputPath: outputPath,
		ReportPath: reportPath,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Report.Source != inputPath || result.Report.Output != outputPath {
		t.Fatalf("unexpected report paths: %#v", result.Report)
	}
	outputData, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(outputPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("output permissions are not 0600: %v %v", info, err)
	}
	var output OutputBundle
	if err := json.Unmarshal(outputData, &output); err != nil {
		t.Fatal(err)
	}
	email := output.Samples[0].Data.(map[string]any)["actor"].(map[string]any)["email"]
	if email != "[EMAIL]" {
		t.Fatalf("email was not replaced: %#v", output.Samples[0].Data)
	}
	reportData, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(reportData), "alice@corp.example") || strings.Contains(string(reportData), "tok_secret") {
		t.Fatalf("report leaked sample data: %s", reportData)
	}
}

func TestExportFilesStillWritesReportOnSemanticChange(t *testing.T) {
	dir := t.TempDir()
	policyPath := filepath.Join(dir, "policy.json")
	inputPath := filepath.Join(dir, "samples.json")
	outputPath := filepath.Join(dir, "shared.json")
	reportPath := filepath.Join(dir, "report.json")
	writeTestFile(t, policyPath, `{"field_replacements":[{"id":"message","path":"event.message","replacement":"[MESSAGE]"}]}`)
	writeTestFile(t, inputPath, `{
		"rules": [{"id": "r", "matchers": [{"path": "event.message", "op": "contains", "value": "login"}]}],
		"samples": [{"id": "s1", "rule_id": "r", "expected_match": true, "data": {"event": {"message": "login failed"}}}]
	}`)
	result, err := ExportFiles(FileOptions{PolicyPath: policyPath, InputPath: inputPath, OutputPath: outputPath, ReportPath: reportPath})
	if !errors.Is(err, ErrSemanticChanged) {
		t.Fatalf("expected ErrSemanticChanged, got %v", err)
	}
	if result == nil || result.Report.Status != StatusFailed {
		t.Fatalf("unexpected result: %#v", result)
	}
	for _, path := range []string{outputPath, reportPath} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("expected %s to be written: %v", path, err)
		}
	}
}

func writeTestFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}
