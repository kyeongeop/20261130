package offline

import (
	"testing"
)

func baseManifest() *Manifest {
	return &Manifest{
		SchemaVersion: SchemaVersion,
		PackageID:     "detections-2026-12",
		Engine: EngineRequirement{
			Name:       "detection-engine",
			MinVersion: "2.0.0",
			MaxVersion: "2.9.9",
		},
		Rules: []Rule{{
			ID:      "auth-bruteforce",
			Version: "1.0.0",
			Pattern: `^login failed for ${ACCOUNT}$`,
		}},
		Variables: []Variable{{
			Name:  "ACCOUNT",
			Value: "admin",
		}},
		Dependencies: []Dependency{{
			Name:    "normalizer",
			Version: "1.4.2",
		}},
		ValidationChecklist: DefaultChecklist(),
	}
}

func TestValidateManifestInstallable(t *testing.T) {
	report := ValidateManifest(baseManifest(), "2.3.0")
	if !report.Valid || !report.Installable || report.TrialOnly {
		t.Fatalf("expected installable report, got %#v", report)
	}
	if report.Mode != ModeInstall {
		t.Fatalf("expected install mode, got %s", report.Mode)
	}
	if len(report.Checks) != len(DefaultChecklist()) {
		t.Fatalf("expected %d checks, got %d", len(DefaultChecklist()), len(report.Checks))
	}
	for _, check := range report.Checks {
		if check.Status != CheckPassed {
			t.Fatalf("check %s unexpectedly returned %s: %s", check.ID, check.Status, check.Message)
		}
	}
}

func TestValidateManifestMissingDependencyVersionIsTrialOnly(t *testing.T) {
	m := baseManifest()
	m.Dependencies = append(m.Dependencies, Dependency{Name: "event-schema"})

	report := ValidateManifest(m, "2.3.0")
	if !report.Valid {
		t.Fatalf("trial-only package must remain structurally valid: %#v", report.Errors)
	}
	if !report.TrialOnly || report.Installable || report.Mode != ModeTrial {
		t.Fatalf("expected trial-only report, got %#v", report)
	}
	if len(report.Warnings) == 0 || report.Warnings[0].Code != "dependency.version_missing" {
		t.Fatalf("expected missing dependency warning, got %#v", report.Warnings)
	}
}

func TestValidateManifestRejectsInvalidRegexp(t *testing.T) {
	m := baseManifest()
	m.Rules[0].Pattern = `[`

	report := ValidateManifest(m, "2.3.0")
	if report.Valid || report.Mode != ModeRejected {
		t.Fatalf("invalid regexp must reject package, got %#v", report)
	}
	if !hasIssue(report.Errors, "rule.regexp_invalid") {
		t.Fatalf("missing regexp issue: %#v", report.Errors)
	}
}

func TestValidateManifestRejectsUndeclaredVariable(t *testing.T) {
	m := baseManifest()
	m.Rules[0].Pattern = `${UNKNOWN_VARIABLE}`

	report := ValidateManifest(m, "2.3.0")
	if report.Valid {
		t.Fatalf("undeclared variable must reject package")
	}
	if !hasIssue(report.Errors, "rule.variable_undefined") {
		t.Fatalf("missing variable issue: %#v", report.Errors)
	}
}

func TestValidateManifestChecksEngineRange(t *testing.T) {
	tests := []struct {
		name    string
		version string
		valid   bool
	}{
		{name: "below minimum", version: "1.9.0", valid: false},
		{name: "inside range", version: "2.5.1", valid: true},
		{name: "above maximum", version: "3.0.0", valid: false},
		{name: "prerelease below minimum", version: "2.0.0-rc.1", valid: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			report := ValidateManifest(baseManifest(), test.version)
			if report.Valid != test.valid {
				t.Fatalf("version %s: expected valid=%t, got %#v", test.version, test.valid, report.Errors)
			}
		})
	}
}

func TestValidateManifestRequiresInstalledEngineVersion(t *testing.T) {
	report := ValidateManifest(baseManifest(), "")
	if report.Valid {
		t.Fatalf("receiver must not install without verifying engine version")
	}
	if !hasIssue(report.Errors, "engine.version_unverified") {
		t.Fatalf("missing unverified engine issue: %#v", report.Errors)
	}
}

func TestValidateManifestRequiresChecklist(t *testing.T) {
	m := baseManifest()
	m.ValidationChecklist = nil
	report := ValidateManifest(m, "2.3.0")
	if report.Valid {
		t.Fatalf("package without validation checklist must be rejected")
	}
}

func TestCompareVersions(t *testing.T) {
	tests := []struct {
		left, right string
		want        int
	}{
		{"1.9.0", "1.10.0", -1},
		{"2.0.0", "2.0.0", 0},
		{"2.0.0", "2.0.0-rc.1", 1},
		{"2.0.0-alpha.1", "2.0.0-alpha.2", -1},
		{"2.0.0-alpha.9", "2.0.0-alpha.10", -1},
	}
	for _, test := range tests {
		got, err := CompareVersions(test.left, test.right)
		if err != nil {
			t.Fatalf("compare %s and %s: %v", test.left, test.right, err)
		}
		if got != test.want {
			t.Fatalf("compare %s and %s: want %d, got %d", test.left, test.right, test.want, got)
		}
	}
}

func hasIssue(issues []Issue, code string) bool {
	for _, issue := range issues {
		if issue.Code == code {
			return true
		}
	}
	return false
}
