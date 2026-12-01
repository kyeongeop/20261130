package offline

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInstallManifestInstallableReplacesCurrent(t *testing.T) {
	stateDir := t.TempDir()
	current := filepath.Join(stateDir, "current")
	if err := os.MkdirAll(current, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(current, "rules.json"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	result, err := InstallManifest(baseManifest(), InstallOptions{
		StateDir:               stateDir,
		InstalledEngineVersion: "2.3.0",
		Now:                    time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if result.Mode != ModeInstall || !result.Deployed || result.Trial {
		t.Fatalf("unexpected result: %#v", result)
	}
	if result.TargetDir != current {
		t.Fatalf("unexpected target: %s", result.TargetDir)
	}
	data, err := os.ReadFile(filepath.Join(current, "rules.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "old") {
		t.Fatalf("current rules were not replaced by install: %s", data)
	}
	if _, err := os.Stat(filepath.Join(current, "deployment.json")); err != nil {
		t.Fatalf("deployment record missing: %v", err)
	}
}

func TestInstallMissingVersionIsTrialAndPreservesCurrent(t *testing.T) {
	stateDir := t.TempDir()
	current := filepath.Join(stateDir, "current")
	if err := os.MkdirAll(current, 0o755); err != nil {
		t.Fatal(err)
	}
	sentinel := filepath.Join(current, "rules.json")
	if err := os.WriteFile(sentinel, []byte("production-rules"), 0o644); err != nil {
		t.Fatal(err)
	}

	m := baseManifest()
	m.Dependencies = append(m.Dependencies, Dependency{Name: "event-schema"})
	result, err := InstallManifest(m, InstallOptions{
		StateDir:               stateDir,
		InstalledEngineVersion: "2.3.0",
	})
	if err != nil {
		t.Fatalf("trial deployment failed: %v", err)
	}
	if result.Mode != ModeTrial || !result.Trial || !result.Deployed {
		t.Fatalf("expected trial deployment, got %#v", result)
	}
	if !strings.Contains(result.Reason, "event-schema") {
		t.Fatalf("trial reason should mention missing dependency: %s", result.Reason)
	}

	got, err := os.ReadFile(sentinel)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "production-rules" {
		t.Fatalf("trial deployment modified current rules: %s", got)
	}
	wantTarget := filepath.Join(stateDir, "trials", m.PackageID)
	if result.TargetDir != wantTarget {
		t.Fatalf("trial target = %s, want %s", result.TargetDir, wantTarget)
	}
	if _, err := os.Stat(filepath.Join(wantTarget, "deployment.json")); err != nil {
		t.Fatalf("trial deployment record missing: %v", err)
	}
}

func TestInstallForceTrialDoesNotTouchCurrent(t *testing.T) {
	stateDir := t.TempDir()
	current := filepath.Join(stateDir, "current")
	if err := os.MkdirAll(current, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(current, "marker"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	result, err := InstallManifest(baseManifest(), InstallOptions{
		StateDir:               stateDir,
		InstalledEngineVersion: "2.3.0",
		ForceTrial:             true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Mode != ModeTrial || !result.Trial {
		t.Fatalf("forced trial must stay in trial mode: %#v", result)
	}
	data, err := os.ReadFile(filepath.Join(current, "marker"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "keep" {
		t.Fatalf("forced trial changed current state: %s", data)
	}
}

func TestInvalidPackageWritesNothing(t *testing.T) {
	stateDir := t.TempDir()
	m := baseManifest()
	m.Rules[0].Pattern = `[`

	result, err := InstallManifest(m, InstallOptions{
		StateDir:               stateDir,
		InstalledEngineVersion: "2.3.0",
	})
	if err == nil {
		t.Fatalf("invalid package unexpectedly installed")
	}
	if !strings.Contains(err.Error(), ErrInvalidPackage.Error()) {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Deployed {
		t.Fatalf("invalid package reported deployed: %#v", result)
	}
	entries, readErr := os.ReadDir(stateDir)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if len(entries) != 0 {
		t.Fatalf("invalid package created state entries: %#v", entries)
	}
}

func TestInstallPackageRejectsMalformedManifest(t *testing.T) {
	stateDir := t.TempDir()
	packageDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(packageDir, ManifestFileName), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := InstallPackage(packageDir, InstallOptions{
		StateDir:               stateDir,
		InstalledEngineVersion: "2.3.0",
	})
	if err == nil {
		t.Fatalf("malformed manifest unexpectedly installed")
	}
}

func TestCreatePackageAddsChecklistAndKeepsTrialDecision(t *testing.T) {
	outDir := filepath.Join(t.TempDir(), "bundle")
	m := baseManifest()
	m.SchemaVersion = ""
	m.ValidationChecklist = nil
	m.Dependencies = append(m.Dependencies, Dependency{Name: "event-schema"})
	input := filepath.Join(t.TempDir(), "input.json")
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, data, 0o644); err != nil {
		t.Fatal(err)
	}

	created, report, err := CreatePackage(input, outDir,
		time.Date(2026, 12, 1, 1, 2, 3, 0, time.UTC))
	if err != nil {
		t.Fatalf("create package: %v", err)
	}
	if created.SchemaVersion != SchemaVersion || created.CreatedAt != "2026-12-01T01:02:03Z" {
		t.Fatalf("generated metadata missing: %#v", created)
	}
	if len(created.ValidationChecklist) != len(DefaultChecklist()) {
		t.Fatalf("checklist not generated: %#v", created.ValidationChecklist)
	}
	if !report.Valid || !report.TrialOnly {
		t.Fatalf("generated package should be valid and trial-only: %#v", report)
	}

	loaded, err := LoadPackage(outDir)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.PackageID != m.PackageID {
		t.Fatalf("loaded package id = %s", loaded.PackageID)
	}
	if loaded.Dependencies[1].Version != "" {
		t.Fatalf("generator invented a dependency version: %#v", loaded.Dependencies[1])
	}
}

func TestParseManifestRejectsTrailingJSON(t *testing.T) {
	_, err := ParseManifest([]byte(`{"schema_version":"1.0"} {"other":true}`))
	if err == nil {
		t.Fatalf("trailing JSON unexpectedly accepted")
	}
}
