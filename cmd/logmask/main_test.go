package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunProcessAndCrossTenantBlock(t *testing.T) {
	root := "../../testdata"
	outputOK := filepath.Join(t.TempDir(), "payments-masked.jsonl")

	err := runProcess([]string{
		"-policies", filepath.Join(root, "policies.json"),
		"-tenant", "team-payments",
		"-input", filepath.Join(root, "payments.jsonl"),
		"-output", outputOK,
	})
	if err != nil {
		t.Fatalf("runProcess: %v", err)
	}

	content, err := os.ReadFile(outputOK)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	text := string(content)
	if strings.Contains(text, "6222021234567890123") || strings.Contains(text, "13800138000") {
		t.Fatalf("sensitive values leaked into output:\n%s", text)
	}
	if !strings.Contains(text, "***REDACTED***8000") {
		t.Fatalf("expected masked tail in output:\n%s", text)
	}
	if !strings.Contains(text, "plain diagnostic line without json") {
		t.Fatalf("non-JSON diagnostic line dropped:\n%s", text)
	}

	blockedOutput := filepath.Join(t.TempDir(), "blocked.jsonl")
	err = runProcess([]string{
		"-policies", filepath.Join(root, "policies.json"),
		"-tenant", "team-payments",
		"-input", filepath.Join(root, "payments.jsonl"),
		"-output", blockedOutput,
		"-export-as", "team-health",
	})
	if err == nil || !strings.Contains(err.Error(), "cross-tenant") {
		t.Fatalf("expected cross-tenant block, got %v", err)
	}
	blocked, readErr := os.ReadFile(blockedOutput)
	if readErr != nil {
		t.Fatalf("read blocked output: %v", readErr)
	}
	if len(blocked) != 0 {
		t.Fatalf("blocked export wrote data: %q", blocked)
	}
}

func TestRunOverview(t *testing.T) {
	err := runOverview([]string{
		"-policies", filepath.Join("../../testdata", "policies.json"),
	})
	if err != nil {
		t.Fatalf("runOverview: %v", err)
	}
}
