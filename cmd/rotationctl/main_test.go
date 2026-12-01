package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"keyrotation/rotation"
)

const passingRequest = `{
  "config": {
    "service_id": "payments-api",
    "namespace": "production",
    "config_name": "payments-api",
    "secret_name": "payments-signing-key",
    "key_name": "payments-signing",
    "version": 7
  },
  "permissions": [
    "secrets.read",
    "secrets.write",
    "keys.derive",
    "secrets.rollback"
  ]
}`

func runJSON(t *testing.T, input string) (int, rotation.RehearsalReport, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run([]string{"-input", "-"}, strings.NewReader(input), &stdout, &stderr)
	var report rotation.RehearsalReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decode stdout: %v\nstdout: %s\nstderr: %s", err, stdout.String(), stderr.String())
	}
	return code, report, stderr.String()
}

func TestRunPrintsPassingRehearsalReport(t *testing.T) {
	code, report, stderr := runJSON(t, passingRequest)
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %s", code, stderr)
	}
	if report.Mode != "rehearsal" || report.Status != rotation.StatusPassed {
		t.Fatalf("report = %+v", report)
	}
	if len(report.MissingPermissions) != 0 || len(report.Failures) != 0 {
		t.Fatalf("unexpected findings: %+v %+v", report.MissingPermissions, report.Failures)
	}
}

func TestRunReturnsFailureForMissingPermissions(t *testing.T) {
	input := strings.Replace(passingRequest, `[
    "secrets.read",
    "secrets.write",
    "keys.derive",
    "secrets.rollback"
  ]`, `["secrets.read"]`, 1)
	code, report, stderr := runJSON(t, input)
	if code != 1 {
		t.Fatalf("exit code = %d, stderr = %s", code, stderr)
	}
	if len(report.MissingPermissions) != 3 {
		t.Fatalf("missing permissions = %+v", report.MissingPermissions)
	}
	if report.FailedStep == "" || report.FailureLocation == "" {
		t.Fatalf("failure location missing: %+v", report)
	}
}

func TestRunRejectsMalformedJSON(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"-input", "-"}, strings.NewReader(`{"config":`), &stdout, &stderr)
	if code != 2 {
		t.Fatalf("exit code = %d", code)
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %s", stdout.String())
	}
	if !strings.Contains(stderr.String(), "decode rehearsal request") {
		t.Fatalf("stderr = %s", stderr.String())
	}
}
