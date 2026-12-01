package console

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestHTTPFourEyesFlowAndCSRF(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "http.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if _, _, err := store.EnsureAdmins(context.Background(), []AdminSeed{
		{Username: "alice", Password: "alice-password-123"},
		{Username: "bob", Password: "bob-password-1234"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.SeedDemoKeys(context.Background()); err != nil {
		t.Fatal(err)
	}
	service := NewService(store)
	server := httptest.NewServer(NewServer(service, nil, false).Handler())
	defer server.Close()

	resp, err := http.Get(server.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !bytes.Contains(body, []byte("生产密钥轮换控制台")) {
		t.Fatalf("index status=%d body=%s", resp.StatusCode, body)
	}

	alice, aliceCSRF := loginTestClient(t, server.URL, "alice", "alice-password-123")
	state := getState(t, alice, server.URL)
	keyID := state.Keys[0].ID

	status, _ := requestJSON(t, alice, http.MethodPost, server.URL+"/api/approvals",
		"", map[string]any{
			"action": ActionDestroyKey, "target_id": keyID,
			"payload": map[string]any{}, "reason": "retire compromised key",
		})
	if status != http.StatusForbidden {
		t.Fatalf("missing CSRF status = %d, want 403", status)
	}

	status, responseBody := requestJSON(t, alice, http.MethodPost, server.URL+"/api/approvals",
		aliceCSRF, map[string]any{
			"action": ActionDestroyKey, "target_id": keyID,
			"payload": map[string]any{}, "reason": "retire compromised key",
		})
	if status != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", status, responseBody)
	}
	var created ApprovalResult
	if err := json.Unmarshal(responseBody, &created); err != nil {
		t.Fatal(err)
	}

	status, _ = requestJSON(t, alice, http.MethodPost,
		server.URL+"/api/approvals/"+created.Approval.ID+"/approve", aliceCSRF,
		map[string]any{"note": "self"})
	if status != http.StatusForbidden {
		t.Fatalf("self approval status = %d, want 403", status)
	}

	bob, bobCSRF := loginTestClient(t, server.URL, "bob", "bob-password-1234")
	status, responseBody = requestJSON(t, bob, http.MethodPost,
		server.URL+"/api/approvals/"+created.Approval.ID+"/approve", bobCSRF,
		map[string]any{"note": "reviewed"})
	if status != http.StatusOK {
		t.Fatalf("approve status=%d body=%s", status, responseBody)
	}

	status, responseBody = requestJSON(t, alice, http.MethodPost,
		server.URL+"/api/approvals/"+created.Approval.ID+"/execute", aliceCSRF, map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("execute status=%d body=%s", status, responseBody)
	}
	state = getState(t, alice, server.URL)
	if state.Keys[0].Status != "destroyed" && state.Keys[1].Status != "destroyed" {
		t.Fatalf("no key was destroyed: %+v", state.Keys)
	}

	status, responseBody = requestJSON(t, alice, http.MethodGet, server.URL+"/api/audit", "", nil)
	if status != http.StatusOK {
		t.Fatalf("audit status=%d body=%s", status, responseBody)
	}
	var audit AuditResult
	if err := json.Unmarshal(responseBody, &audit); err != nil {
		t.Fatal(err)
	}
	if audit.Integrity != "ok" {
		t.Fatalf("audit integrity = %s", audit.Integrity)
	}
}

func loginTestClient(t *testing.T, baseURL, username, password string) (*http.Client, string) {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar}
	status, body := requestJSON(t, client, http.MethodPost, baseURL+"/api/login", "",
		map[string]string{"username": username, "password": password})
	if status != http.StatusOK {
		t.Fatalf("login status=%d body=%s", status, body)
	}
	var result LoginResult
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatal(err)
	}
	return client, result.CSRFToken
}

func getState(t *testing.T, client *http.Client, baseURL string) stateResponse {
	t.Helper()
	status, body := requestJSON(t, client, http.MethodGet, baseURL+"/api/state", "", nil)
	if status != http.StatusOK {
		t.Fatalf("state status=%d body=%s", status, body)
	}
	var state stateResponse
	if err := json.Unmarshal(body, &state); err != nil {
		t.Fatal(err)
	}
	return state
}

func requestJSON(t *testing.T, client *http.Client, method, url, csrf string, payload any) (int, []byte) {
	t.Helper()
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		body = strings.NewReader(string(data))
	}
	request, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Accept", "application/json")
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if csrf != "" {
		request.Header.Set("X-CSRF-Token", csrf)
	}
	resp, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, data
}
