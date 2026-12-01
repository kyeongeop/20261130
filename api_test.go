package rotation

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDashboardAndSyncAPI(t *testing.T) {
	service, clock, _ := testService(t)
	addEnvironment(t, service, "test")
	addEnvironment(t, service, "prod")
	addPlan(t, service, "test", "test-plan-v1", 1)
	if _, err := service.SyncMany(context.Background(), SyncRequest{
		SourceEnvironment:  "test",
		TargetEnvironments: []string{"prod"},
	}); err != nil {
		t.Fatalf("initial sync: %v", err)
	}
	prodKey := rotate(t, service, "prod")
	rotate(t, service, "test")
	clock.Advance(10 * time.Second)
	addPlan(t, service, "test", "test-plan-v2", 2)
	clock.Advance(20 * time.Second)

	server := httptest.NewServer(NewAPI(service))
	defer server.Close()

	page, err := server.Client().Get(server.URL + "/")
	if err != nil {
		t.Fatalf("get dashboard page: %v", err)
	}
	pageBody := make([]byte, 512)
	_, _ = page.Body.Read(pageBody)
	page.Body.Close()
	if page.StatusCode != http.StatusOK ||
		!bytes.Contains(pageBody, []byte("跨环境密钥轮换看板")) {
		t.Fatalf("dashboard page status = %d", page.StatusCode)
	}

	response, err := server.Client().Get(server.URL + "/api/dashboard")
	if err != nil {
		t.Fatalf("get dashboard: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("dashboard status = %d", response.StatusCode)
	}
	var dashboard Dashboard
	if err := json.NewDecoder(response.Body).Decode(&dashboard); err != nil {
		t.Fatalf("decode dashboard: %v", err)
	}
	if len(dashboard.OutOfSyncEnvironments) != 1 ||
		dashboard.OutOfSyncEnvironments[0] != "prod" {
		t.Fatalf("dashboard out-of-sync = %v", dashboard.OutOfSyncEnvironments)
	}
	for _, environment := range dashboard.Environments {
		if environment.ID != "prod" {
			continue
		}
		if environment.OutOfSyncForSeconds == nil ||
			*environment.OutOfSyncForSeconds < 20 {
			t.Fatal("dashboard omitted out-of-sync duration")
		}
		if environment.Key.Fingerprint == "" {
			t.Fatal("dashboard omitted key fingerprint metadata")
		}
	}

	result := postJSON[MultiEnvironmentSyncResult](t, server.URL+"/api/sync", SyncRequest{
		SourceEnvironment:  "test",
		TargetEnvironments: []string{"prod"},
	})
	if len(result.Targets) != 1 || result.Targets[0].KeyCopied {
		t.Fatalf("unexpected multi-environment sync result: %+v", result)
	}
	prod, err := service.store.GetEnvironment(context.Background(), "prod")
	if err != nil {
		t.Fatalf("load prod: %v", err)
	}
	if prod.CurrentKeyID != prodKey.ID {
		t.Fatalf("sync copied or changed prod key: %s", prod.CurrentKeyID)
	}
	if prod.CurrentPlanVersion != 2 {
		t.Fatalf("prod plan version = %d, want 2", prod.CurrentPlanVersion)
	}

	pauseResponse := postRaw(t, server.URL+"/api/environments/prod/pause", nil)
	pauseResponse.Body.Close()
	if pauseResponse.StatusCode != http.StatusOK {
		t.Fatalf("pause status = %d", pauseResponse.StatusCode)
	}
	if _, err := service.Pause(context.Background(), "prod"); err != nil {
		t.Fatalf("service pause: %v", err)
	}
	if _, err := service.Pause(context.Background(), "test"); err != nil {
		t.Fatalf("pause test: %v", err)
	}

	rollbackResponse := postRaw(t, server.URL+"/api/environments/prod/rollback", nil)
	rollbackResponse.Body.Close()
	if rollbackResponse.StatusCode != http.StatusOK {
		t.Fatalf("rollback status = %d", rollbackResponse.StatusCode)
	}
}

func postJSON[T any](t *testing.T, url string, value any) T {
	t.Helper()
	body, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("encode request: %v", err)
	}
	response, err := http.Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("post %s: %v", url, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("post %s status = %d", url, response.StatusCode)
	}
	var result T
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return result
}

func postRaw(t *testing.T, url string, body []byte) *http.Response {
	t.Helper()
	reader := bytes.NewReader(body)
	response, err := http.Post(url, "application/json", reader)
	if err != nil {
		t.Fatalf("post %s: %v", url, err)
	}
	return response
}
