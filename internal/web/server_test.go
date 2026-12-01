package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"keyrotationconsole/internal/rotation"
)

func newTestServer(t *testing.T) (*httptest.Server, *rotation.Service) {
	t.Helper()
	store, err := rotation.OpenStore(t.Context(), t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})
	service := rotation.NewService(store)
	server := httptest.NewServer(New(service).Handler())
	t.Cleanup(server.Close)
	return server, service
}

func doJSON(t *testing.T, client *http.Client, method, url string, body any, target any) int {
	t.Helper()
	var payload []byte
	var err error
	if body != nil {
		payload, err = json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request: %v", err)
		}
	}
	request, err := http.NewRequest(method, url, bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("create request: %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	defer response.Body.Close()
	if target != nil {
		if err := json.NewDecoder(response.Body).Decode(target); err != nil {
			t.Fatalf("decode response: %v", err)
		}
	}
	return response.StatusCode
}

func TestHTTPRollingRotationCompletes(t *testing.T) {
	server, _ := newTestServer(t)

	response, err := server.Client().Get(server.URL + "/")
	if err != nil {
		t.Fatalf("load console: %v", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("console status = %d, want 200", response.StatusCode)
	}

	var result struct {
		Rotation rotation.Rotation `json:"rotation"`
	}
	status := doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/rotations",
		map[string]int{"batchSize": 2, "observeSeconds": 0}, &result)
	if status != http.StatusCreated {
		t.Fatalf("start status = %d, want 201", status)
	}
	if result.Rotation.Status != rotation.RotationCompleted {
		t.Fatalf("rotation status = %q, want completed", result.Rotation.Status)
	}

	var state rotation.State
	status = doJSON(t, server.Client(), http.MethodGet, server.URL+"/api/state", nil, &state)
	if status != http.StatusOK {
		t.Fatalf("state status = %d, want 200", status)
	}
	for _, consumer := range state.Consumers {
		if consumer.WriteVersion != 2 {
			t.Errorf("%s write version = %d, want 2", consumer.ID, consumer.WriteVersion)
		}
		if len(consumer.ReadVersions) != 1 || consumer.ReadVersions[0] != 2 {
			t.Errorf("%s read versions = %v, want [2]", consumer.ID, consumer.ReadVersions)
		}
	}
}

func TestHTTPBatchFailureReturnsPreservedState(t *testing.T) {
	server, _ := newTestServer(t)

	status := doJSON(t, server.Client(), http.MethodPatch,
		server.URL+"/api/consumers/consumer-03/health",
		map[string]bool{"healthy": false}, nil)
	if status != http.StatusOK {
		t.Fatalf("health status = %d, want 200", status)
	}

	var result struct {
		Rotation rotation.Rotation `json:"rotation"`
		State    rotation.State    `json:"state"`
	}
	status = doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/rotations",
		map[string]int{"batchSize": 2, "observeSeconds": 20}, &result)
	if status != http.StatusCreated {
		t.Fatalf("start status = %d, want 201", status)
	}
	if result.Rotation.Status != rotation.RotationFailed || result.Rotation.FailedBatch == nil ||
		*result.Rotation.FailedBatch != 2 {
		t.Fatalf("rotation = %+v, want failed at batch 2", result.Rotation)
	}
	for _, batch := range result.Rotation.Batches {
		if batch.BatchNo >= 3 && batch.Status != rotation.BatchPending {
			t.Errorf("batch %d status = %q, want pending", batch.BatchNo, batch.Status)
		}
	}

	status = doJSON(t, server.Client(), http.MethodPost, server.URL+"/api/rotations",
		map[string]int{"batchSize": 2, "observeSeconds": 20}, nil)
	if status != http.StatusConflict {
		t.Fatalf("second start status = %d, want 409", status)
	}
}
