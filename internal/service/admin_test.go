package service

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAdminOverviewCountsAndSummaryOnly(t *testing.T) {
	app := newService(t)

	paymentsTask, _ := app.CreateTask("p-1", "team-payments")
	_, _ = app.Ingest(paymentsTask.ID(), strings.NewReader(strings.Join([]string{
		`{"phone":"13800138000","card_number":"6222021234567890123"}`,
		`{"user":"b"}`,
	}, "\n")))
	healthTask, _ := app.CreateTask("h-1", "team-health")
	_, _ = app.Ingest(healthTask.ID(), strings.NewReader(`{"patient_name":"Carol Danvers"}`))

	overview := app.AdminOverview()
	if overview.TenantCount != 2 || overview.TaskCount != 2 {
		t.Fatalf("top counts = %+v", overview)
	}

	summaries := map[string]TenantSummary{}
	for _, summary := range overview.Tenants {
		summaries[summary.TenantID] = summary
	}

	payments := summaries["team-payments"]
	if payments.RetentionDays != 30 || payments.FieldCount != 3 {
		t.Fatalf("payments summary = %+v", payments)
	}
	if payments.TaskCount != 1 || payments.LineCount != 2 || payments.MaskedCount != 1 {
		t.Fatalf("payments counts = %+v", payments)
	}

	health := summaries["team-health"]
	if health.RetentionDays != 7 || health.TaskCount != 1 || health.MaskedCount != 1 {
		t.Fatalf("health summary = %+v", health)
	}

	encoded, err := json.Marshal(overview)
	if err != nil {
		t.Fatalf("marshal overview: %v", err)
	}
	payload := string(encoded)
	for _, secret := range []string{"13800138000", "6222021234567890123", "Carol Danvers"} {
		if strings.Contains(payload, secret) {
			t.Fatalf("overview leaks sensitive value %q: %s", secret, payload)
		}
	}
	if !strings.Contains(payload, "retention_days") || !strings.Contains(payload, "field_count") {
		t.Fatalf("overview missing policy summary fields: %s", payload)
	}
}
