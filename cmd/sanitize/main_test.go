package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRunAndVerifyCommands(t *testing.T) {
	work := t.TempDir()
	outputPath := filepath.Join(work, "out.log")
	auditDir := filepath.Join(work, "audit")

	if err := runCmd([]string{
		"-rules", "../../testdata/rules/rules_v1.json",
		"-input", "../../testdata/logs/sample.log",
		"-output", outputPath,
		"-audit-dir", auditDir,
		"-operator", "cli-user",
	}); err != nil {
		t.Fatalf("runCmd: %v", err)
	}
	content, err := os.ReadFile(filepath.Join(auditDir, "audit.log"))
	if err != nil {
		t.Fatalf("audit log missing: %v", err)
	}
	if len(content) == 0 {
		t.Fatal("audit log is empty")
	}
	if err := verifyCmd([]string{"-audit-dir", auditDir}); err != nil {
		t.Fatalf("verifyCmd: %v", err)
	}
}

func TestRunRejectsMissingFlags(t *testing.T) {
	if err := runCmd([]string{"-input", "x"}); err == nil {
		t.Fatal("missing required flags must error")
	}
	if err := verifyCmd(nil); err == nil {
		t.Fatal("verify without audit-dir must error")
	}
}
