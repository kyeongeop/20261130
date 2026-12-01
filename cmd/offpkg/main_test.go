package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testInput = `{
  "schema_version": "1.0",
  "package_id": "cli-test",
  "engine": {"name": "detection-engine", "min_version": "2.0.0"},
  "rules": [{"id": "rule-1", "version": "1.0.0", "pattern": "login-failed"}],
  "variables": [],
  "dependencies": [{"name": "normalizer"}]
}`

func TestCreateValidateAndTrialInstall(t *testing.T) {
	root := t.TempDir()
	input := filepath.Join(root, "input.json")
	bundle := filepath.Join(root, "bundle")
	state := filepath.Join(root, "state")
	if err := os.WriteFile(input, []byte(testInput), 0o644); err != nil {
		t.Fatal(err)
	}

	code, err := run([]string{"create", "-input", input, "-out", bundle}, &bytes.Buffer{}, &bytes.Buffer{})
	if code != 0 || err != nil {
		t.Fatalf("create: code=%d err=%v", code, err)
	}

	var stdout, stderr bytes.Buffer
	code, err = run([]string{
		"validate", "-package", bundle, "-engine-version", "2.1.0",
	}, &stdout, &stderr)
	if code != 0 || err != nil {
		t.Fatalf("validate: code=%d err=%v stderr=%s", code, err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "trial_only: true") {
		t.Fatalf("validate did not report trial-only:\n%s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	code, err = run([]string{
		"install", "-package", bundle, "-state", state, "-engine-version", "2.1.0",
	}, &stdout, &stderr)
	if code != 0 || err != nil {
		t.Fatalf("install: code=%d err=%v stderr=%s", code, err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "deployed package as trial") {
		t.Fatalf("install output:\n%s", stdout.String())
	}
	if _, err := os.Stat(filepath.Join(state, "trials", "cli-test", "deployment.json")); err != nil {
		t.Fatalf("trial deployment missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(state, "current")); !os.IsNotExist(err) {
		t.Fatalf("trial install must not create current state")
	}
}

func TestValidateRejectsIncompatibleEngineCLI(t *testing.T) {
	root := t.TempDir()
	input := filepath.Join(root, "input.json")
	bundle := filepath.Join(root, "bundle")
	if err := os.WriteFile(input, []byte(testInput), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, err := run([]string{"create", "-input", input, "-out", bundle}, &bytes.Buffer{}, &bytes.Buffer{}); code != 0 || err != nil {
		t.Fatalf("create: code=%d err=%v", code, err)
	}

	var stdout, stderr bytes.Buffer
	code, err := run([]string{
		"validate", "-package", bundle, "-engine-version", "1.9.9",
	}, &stdout, &stderr)
	if code != 2 || err == nil {
		t.Fatalf("might reject incompatible engine: code=%d err=%v", code, err)
	}
	if !strings.Contains(stdout.String(), "engine.version_incompatible") {
		t.Fatalf("missing incompatibility detail:\n%s", stdout.String())
	}
}
