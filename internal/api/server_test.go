package api_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"keyconsole/internal/api"
	"keyconsole/internal/engine"
	_ "keyconsole/internal/filedrv"
	"keyconsole/internal/secure"
	"keyconsole/internal/store"
)

type env struct {
	server    *httptest.Server
	masterKey []byte
}

func newEnv(t *testing.T) *env {
	t.Helper()
	path := filepath.Join(t.TempDir(), "db.json")
	db, err := sql.Open("keyfile", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	st := store.New(db)
	if err := st.Migrate(); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	masterKey := make([]byte, 32)
	cipher, err := secure.NewCipher(masterKey)
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	logger := log.New(io.Discard, "", 0)
	eng := engine.New(st, engine.LogNotifier{Logger: logger}, nil, masterKey, logger)
	handler := api.NewServer(st, eng, cipher, masterKey, logger).Handler()
	return &env{server: httptest.NewServer(handler), masterKey: masterKey}
}

func (e *env) do(t *testing.T, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, e.server.URL+path, reader)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var decoded map[string]any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &decoded); err != nil {
			var arr []map[string]any
			if err2 := json.Unmarshal(raw, &arr); err2 != nil {
				t.Fatalf("decode %q: %v", string(raw), err)
			}
			generic := make([]any, len(arr))
			for i, item := range arr {
				generic[i] = item
			}
			decoded = map[string]any{"array": generic}
		}
	}
	return resp.StatusCode, decoded
}

func TestFullNotificationLifecycle(t *testing.T) {
	e := newEnv(t)
	expires := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)

	status, created := e.do(t, http.MethodPost, "/api/v1/keys", map[string]any{
		"name":            "payments-signing",
		"owner":           "team-payments",
		"secret":          "super-secret-value",
		"severity":        "high",
		"rotationLeadSec": 86400,
		"expiresAt":       expires,
	})
	if status != http.StatusCreated {
		t.Fatalf("create status = %d body=%v", status, created)
	}
	keyID := int64(created["id"].(float64))
	token, _ := created["ownerToken"].(string)
	if token == "" {
		t.Fatal("owner token must be returned once at creation")
	}

	// The list view must never include the token or the secret.
	_, list := e.do(t, http.MethodGet, "/api/v1/keys", nil)
	items, _ := list["array"].([]any)
	if len(items) == 0 {
		t.Fatal("expected at least one key in list")
	}
	if _, ok := items[0].(map[string]any)["ownerToken"]; ok {
		t.Fatal("list response leaked owner token")
	}

	status, plan := e.do(t, http.MethodGet, "/api/v1/keys/1/plan", nil)
	if status != http.StatusOK {
		t.Fatalf("plan status = %d", status)
	}
	points, ok := plan["points"].([]any)
	if !ok || len(points) == 0 {
		t.Fatalf("expected reminder points, got %v", plan)
	}

	// Requesting an oversized silence window must be clamped server-side.
	status, ack := e.do(t, http.MethodPost, "/api/v1/keys/1/acknowledgments", map[string]any{
		"owner":      "team-payments",
		"ownerToken": token,
		"silenceSec": 10 * 24 * 3600,
	})
	if status != http.StatusCreated {
		t.Fatalf("ack status = %d body=%v", status, ack)
	}
	if ack["clampedToCap"] != true {
		t.Fatalf("expected clamp flag, got %v", ack)
	}
	capSec := int64(plan["silenceCapSec"].(float64))
	if int64(ack["grantedSec"].(float64)) != capSec {
		t.Fatalf("granted=%v cap=%d", ack["grantedSec"], capSec)
	}

	// A forged token is rejected.
	status, bad := e.do(t, http.MethodPost, "/api/v1/keys/1/acknowledgments", map[string]any{
		"owner":      "team-payments",
		"ownerToken": "forged",
		"silenceSec": 60,
	})
	if status != http.StatusUnauthorized {
		t.Fatalf("forged token status = %d body=%v", status, bad)
	}

	// Silence state is queryable.
	status, silence := e.do(t, http.MethodGet, "/api/v1/keys/1/silence", nil)
	if status != http.StatusOK || silence["active"] != true {
		t.Fatalf("silence status=%d body=%v", status, silence)
	}

	// Rotation closes the lifecycle and marks scheduled reminders rotated.
	newExpiry := time.Now().Add(30 * 24 * time.Hour).UTC().Format(time.RFC3339)
	status, rotated := e.do(t, http.MethodPost, "/api/v1/keys/1/rotate", map[string]any{
		"newSecret":    "rotated-secret",
		"newExpiresAt": newExpiry,
	})
	if status != http.StatusOK {
		t.Fatalf("rotate status = %d body=%v", status, rotated)
	}
	if rotated["rotatedAt"] == nil {
		t.Fatal("rotated key should carry a rotation timestamp")
	}

	// A fresh plan is scheduled for the new expiry after rotation.
	status, newPlan := e.do(t, http.MethodGet, "/api/v1/keys/1/plan", nil)
	if status != http.StatusOK || len(newPlan["points"].([]any)) == 0 {
		t.Fatalf("post-rotation plan missing, status=%d body=%v", status, newPlan)
	}

	_, reminders := e.do(t, http.MethodGet, "/api/v1/keys/1/reminders", nil)
	if _, ok := reminders["array"]; !ok {
		t.Fatalf("expected reminder list, got %v", reminders)
	}

	// Health and notification feed remain available.
	if status, _ := e.do(t, http.MethodGet, "/healthz", nil); status != http.StatusOK {
		t.Fatalf("healthz status = %d", status)
	}
	if status, _ := e.do(t, http.MethodGet, "/api/v1/notifications", nil); status != http.StatusOK {
		t.Fatalf("notifications status = %d", status)
	}
	_ = keyID
}
