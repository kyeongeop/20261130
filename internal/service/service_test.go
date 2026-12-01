package service

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"logmasking/internal/masking"
	"logmasking/internal/policy"
)

func newService(t *testing.T) *Service {
	t.Helper()
	store, err := policy.Load("../../testdata/policies.json")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return New(store)
}

func TestCreateTaskBindsTenant(t *testing.T) {
	app := newService(t)
	bound, err := app.CreateTask("job-1", "team-payments")
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if bound.TenantID() != "team-payments" {
		t.Fatalf("tenant = %s", bound.TenantID())
	}
	if _, err := app.CreateTask("job-2", "missing"); err != policy.ErrTenantNotFound {
		t.Fatalf("unknown tenant error = %v", err)
	}
}

func TestIngestAndExport(t *testing.T) {
	app := newService(t)
	bound, _ := app.CreateTask("job-1", "team-payments")

	input := strings.NewReader(strings.Join([]string{
		`{"phone":"13800138000","user":"a"}`,
		`{"user":"b"}`,
		"",
	}, "\n"))
	masked, err := app.Ingest(bound.ID(), input)
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	if masked != 1 {
		t.Fatalf("masked = %d, want 1", masked)
	}

	var output bytes.Buffer
	if err := app.Export("team-payments", bound.ID(), &output); err != nil {
		t.Fatalf("Export: %v", err)
	}
	if !strings.Contains(output.String(), masking.RedactionMarker) {
		t.Fatalf("export not masked: %s", output.String())
	}
	if strings.Contains(output.String(), "13800138000") {
		t.Fatalf("raw sensitive value leaked: %s", output.String())
	}
}

func TestCrossTenantExportBlocked(t *testing.T) {
	app := newService(t)
	bound, _ := app.CreateTask("job-1", "team-payments")
	_, _ = app.Ingest(bound.ID(), strings.NewReader(`{"phone":"13800138000"}`))

	var output bytes.Buffer
	err := app.Export("team-health", bound.ID(), &output)
	if err != ErrCrossTenantExport {
		t.Fatalf("expected ErrCrossTenantExport, got %v", err)
	}
	if output.Len() != 0 {
		t.Fatalf("cross-tenant export wrote %d bytes", output.Len())
	}

	if err := app.Export("team-health", "unknown-task", &output); err != ErrTaskNotFound {
		t.Fatalf("expected ErrTaskNotFound, got %v", err)
	}
}

func TestWithinRetention(t *testing.T) {
	app := newService(t)
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	fresh := now.AddDate(0, 0, -5)
	if err := app.WithinRetention("team-health", fresh, now); err != nil {
		t.Fatalf("5-day record under 7-day retention: %v", err)
	}

	expired := now.AddDate(0, 0, -8)
	if err := app.WithinRetention("team-health", expired, now); err != ErrRetentionExpired {
		t.Fatalf("expected ErrRetentionExpired, got %v", err)
	}
}
