package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"keyrotation/audit"
)

func runCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestCLIRequiresAccountabilityFields(t *testing.T) {
	dir := t.TempDir()
	code, _, stderr := runCLI(t, "metadata", "--data-dir", dir, "--key", "payments")
	if code != 2 {
		t.Fatalf("code = %d, want 2; stderr=%s", code, stderr)
	}
	if !strings.Contains(stderr, "--subject, --reason, and --request-id are required") {
		t.Fatalf("unexpected stderr: %s", stderr)
	}
	if _, err := os.Stat(filepath.Join(dir, "audit.jsonl")); !os.IsNotExist(err) {
		t.Fatal("invalid command created an audit file")
	}
}

func TestCLICompleteAuditedFlow(t *testing.T) {
	dir := t.TempDir()
	base := []string{"--data-dir", dir}
	accountability := []string{
		"--subject", "alice@example.com",
		"--reason", "scheduled maintenance",
		"--request-id", "req-1",
	}
	createArgs := append([]string{"create"}, base...)
	createArgs = append(createArgs, "--key", "payments")
	createArgs = append(createArgs, accountability...)
	if code, _, stderr := runCLI(t, createArgs...); code != 0 {
		t.Fatalf("create code=%d stderr=%s", code, stderr)
	}
	metadataArgs := append([]string{"metadata"}, base...)
	metadataArgs = append(metadataArgs, "--key", "payments")
	metadataArgs = append(metadataArgs, accountability...)
	code, stdout, stderr := runCLI(t, metadataArgs...)
	if code != 0 {
		t.Fatalf("metadata code=%d stderr=%s", code, stderr)
	}
	var meta map[string]any
	if err := json.Unmarshal([]byte(stdout), &meta); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stdout, "sealed") || strings.Contains(stdout, "material") {
		t.Fatal("CLI metadata exposed key material")
	}
	auditArgs := []string{"audit", "--data-dir", dir}
	code, stdout, stderr = runCLI(t, auditArgs...)
	if code != 0 {
		t.Fatalf("audit code=%d stderr=%s", code, stderr)
	}
	var entries []audit.Entry
	if err := json.Unmarshal([]byte(stdout), &entries); err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
	for _, entry := range entries {
		if entry.Subject == "" || entry.Reason == "" || entry.RequestID == "" {
			t.Fatalf("missing accountability fields: %+v", entry)
		}
	}
}

func TestCLIRejectsAuditMutationAndDetectsTampering(t *testing.T) {
	dir := t.TempDir()
	base := []string{"--data-dir", dir}
	createArgs := append([]string{"create"}, base...)
	createArgs = append(createArgs,
		"--key", "payments",
		"--subject", "alice", "--reason", "fixture", "--request-id", "req-1")
	if code, _, stderr := runCLI(t, createArgs...); code != 0 {
		t.Fatalf("create code=%d stderr=%s", code, stderr)
	}
	for _, command := range []string{"edit", "delete", "truncate"} {
		code, _, _ := runCLI(t, command, "--data-dir", dir)
		if code != 2 {
			t.Fatalf("%s code = %d, want 2", command, code)
		}
	}
	path := filepath.Join(dir, "audit.jsonl")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	tampered := bytes.Replace(data, []byte(`"reason":"fixture"`), []byte(`"reason":"rewritten"`), 1)
	if bytes.Equal(data, tampered) {
		t.Fatal("could not tamper audit fixture")
	}
	if err := os.WriteFile(path, tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := runCLI(t, "verify", "--data-dir", dir)
	if code != 1 || !strings.Contains(stderr, "integrity") {
		t.Fatalf("verify code=%d stderr=%s", code, stderr)
	}
}
