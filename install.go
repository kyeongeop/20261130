package offline

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type InstallOptions struct {
	StateDir               string
	InstalledEngineVersion string
	ForceTrial             bool
	Now                    time.Time
}

type InstallResult struct {
	Mode      DeploymentMode   `json:"mode"`
	Deployed  bool             `json:"deployed"`
	Trial     bool             `json:"trial"`
	TargetDir string           `json:"target_dir,omitempty"`
	Reason    string           `json:"reason,omitempty"`
	Report    ValidationReport `json:"validation"`
}

type DeploymentRecord struct {
	Mode           DeploymentMode   `json:"mode"`
	PackageID      string           `json:"package_id"`
	DeployedAt     string           `json:"deployed_at"`
	EngineVersion  string           `json:"engine_version,omitempty"`
	ValidationMode DeploymentMode   `json:"validation_mode"`
	Reason         string           `json:"reason,omitempty"`
	Validation     ValidationReport `json:"validation"`
}

// InstallPackage loads and validates a package, then publishes it. Validation
// completes before any state directory is created or modified.
func InstallPackage(packagePath string, opts InstallOptions) (InstallResult, error) {
	m, err := LoadPackage(packagePath)
	if err != nil {
		return InstallResult{Mode: ModeRejected}, err
	}
	return InstallManifest(m, opts)
}

// InstallManifest always re-runs validation. Callers cannot bypass receiver
// checks by handing in a pre-computed report.
func InstallManifest(m *Manifest, opts InstallOptions) (InstallResult, error) {
	report := ValidateManifest(m, opts.InstalledEngineVersion)
	if !report.Valid {
		return InstallResult{Mode: ModeRejected, Report: report},
			fmt.Errorf("%w: %s", ErrInvalidPackage, report.Summary())
	}
	if opts.StateDir == "" {
		return InstallResult{Mode: ModeRejected, Report: report},
			errors.New("state directory is required")
	}

	trial := report.TrialOnly || opts.ForceTrial
	mode := ModeInstall
	reason := ""
	if trial {
		mode = ModeTrial
		reason = trialReason(report, opts.ForceTrial)
	}
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}

	target, err := deploymentTarget(opts.StateDir, m.PackageID, mode)
	if err != nil {
		return InstallResult{Mode: mode, Report: report}, err
	}
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return InstallResult{Mode: mode, Report: report}, fmt.Errorf("create state directory: %w", err)
	}
	stage, err := os.MkdirTemp(parent, ".stage-"+m.PackageID+"-")
	if err != nil {
		return InstallResult{Mode: mode, Report: report}, fmt.Errorf("create staging directory: %w", err)
	}
	defer os.RemoveAll(stage)

	if err := writeDeployment(stage, m, report, mode, reason, opts.InstalledEngineVersion, now); err != nil {
		return InstallResult{Mode: mode, Report: report}, err
	}
	if err := publishDirectory(stage, target); err != nil {
		return InstallResult{Mode: mode, Report: report}, err
	}

	return InstallResult{
		Mode:      mode,
		Deployed:  true,
		Trial:     mode == ModeTrial,
		TargetDir: target,
		Reason:    reason,
		Report:    report,
	}, nil
}

func deploymentTarget(stateDir string, packageID string, mode DeploymentMode) (string, error) {
	if !packageIDPattern.MatchString(packageID) {
		return "", fmt.Errorf("package id %q cannot be used as a deployment path", packageID)
	}
	if mode == ModeTrial {
		return filepath.Join(stateDir, "trials", packageID), nil
	}
	return filepath.Join(stateDir, "current"), nil
}

func trialReason(report ValidationReport, forced bool) string {
	var reasons []string
	for _, warning := range report.Warnings {
		if warning.Code == "dependency.version_missing" || warning.Code == "engine.version_missing" {
			reasons = append(reasons, warning.Message)
		}
	}
	if forced {
		reasons = append(reasons, "trial mode was explicitly requested")
	}
	if len(reasons) == 0 {
		return "package is not installable; trial run only"
	}
	return strings.Join(reasons, "; ")
}

func writeDeployment(
	dir string,
	m *Manifest,
	report ValidationReport,
	mode DeploymentMode,
	reason string,
	engineVersion string,
	now time.Time,
) error {
	if err := WritePackage(dir, m); err != nil {
		return err
	}
	files := []struct {
		name  string
		value any
	}{
		{name: "rules.json", value: m.Rules},
		{name: "variables.json", value: m.Variables},
		{name: "engine-requirements.json", value: m.Engine},
		{name: "validation-checklist.json", value: m.ValidationChecklist},
		{name: "validation-report.json", value: report},
	}
	for _, file := range files {
		if err := writeJSONFile(filepath.Join(dir, file.name), file.value); err != nil {
			return err
		}
	}
	record := DeploymentRecord{
		Mode:           mode,
		PackageID:      m.PackageID,
		DeployedAt:     now.UTC().Format(time.RFC3339),
		EngineVersion:  engineVersion,
		ValidationMode: report.Mode,
		Reason:         reason,
		Validation:     report,
	}
	return writeJSONFile(filepath.Join(dir, "deployment.json"), record)
}

func writeJSONFile(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", filepath.Base(path), err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	return nil
}

func publishDirectory(stage, target string) error {
	backup := stage + ".previous"
	hadTarget := false
	if _, err := os.Lstat(target); err == nil {
		hadTarget = true
		if err := os.Rename(target, backup); err != nil {
			return fmt.Errorf("move existing deployment aside: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect deployment target: %w", err)
	}

	if err := os.Rename(stage, target); err != nil {
		if hadTarget {
			if restoreErr := os.Rename(backup, target); restoreErr != nil {
				return fmt.Errorf("publish deployment: %w (restore also failed: %v)", err, restoreErr)
			}
		}
		return fmt.Errorf("publish deployment: %w", err)
	}
	if hadTarget {
		_ = os.RemoveAll(backup)
	}
	return nil
}
