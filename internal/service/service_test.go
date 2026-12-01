package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"logsanitizer/internal/audit"
)

func TestRunWritesAuditWithoutRawContent(t *testing.T) {
	work := t.TempDir()
	outputPath := filepath.Join(work, "out.log")
	auditDir := filepath.Join(work, "audit")

	record, err := Run(Options{
		RulePath:   "../../testdata/rules/rules_v1.json",
		InputPath:  "../../testdata/logs/sample.log",
		OutputPath: outputPath,
		AuditDir:   auditDir,
		Operator:   "alice",
		JobID:      "job-fixture-1",
		Now:        func() time.Time { return time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if record.JobID != "job-fixture-1" || record.Operator != "alice" {
		t.Fatalf("identity fields wrong: %+v", record)
	}
	if record.Timestamp != "2026-12-01T08:00:00Z" {
		t.Fatalf("timestamp = %q", record.Timestamp)
	}
	if record.Rule.Version != "rules-2026.12.01" || len(record.Rule.RuleIDs) != 3 ||
		len(record.Rule.SourceHash) != 64 {
		t.Fatalf("rule summary wrong: %+v", record.Rule)
	}
	if record.Input.Path != "../../testdata/logs/sample.log" ||
		record.Input.Bytes <= 0 || len(record.Input.Hash) != 64 {
		t.Fatalf("input source wrong: %+v", record.Input)
	}
	if record.Output.SkippedCount != 4 || record.Output.ProcessedCount != 4 ||
		record.Output.ReplacedCount != 4 || record.Output.LineCount != 8 {
		t.Fatalf("output summary wrong: %+v", record.Output)
	}

	output, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	for _, secret := range []string{"13812345678", "alice@example.com", "6222021234567890123", "AKIAEXAMPLE"} {
		if strings.Contains(string(output), secret) {
			t.Fatalf("secret %q leaked into sanitized output", secret)
		}
	}

	auditBytes, err := os.ReadFile(filepath.Join(auditDir, "audit.log"))
	if err != nil {
		t.Fatalf("read audit log: %v", err)
	}
	for _, secret := range []string{"13812345678", "alice@example.com", "6222021234567890123", "AKIAEXAMPLE", "15900001111"} {
		if strings.Contains(string(auditBytes), secret) {
			t.Fatalf("secret %q leaked into audit log", secret)
		}
	}
	if err := audit.Verify(auditDir); err != nil {
		t.Fatalf("audit Verify: %v", err)
	}
}

func TestRunRequiresOperator(t *testing.T) {
	_, err := Run(Options{
		RulePath:   "../../testdata/rules/rules_v1.json",
		InputPath:  "../../testdata/logs/sample.log",
		OutputPath: filepath.Join(t.TempDir(), "out.log"),
		AuditDir:   t.TempDir(),
	})
	if err == nil || !strings.Contains(err.Error(), "operator") {
		t.Fatalf("missing operator must error, got %v", err)
	}
}
