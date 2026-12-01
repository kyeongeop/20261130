package rotation

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"keyrotation/audit"
)

type failingSink struct{}

func (failingSink) Append(audit.Request, audit.Entry) (audit.Entry, error) {
	return audit.Entry{}, errors.New("audit unavailable")
}

func testRequest(id string) audit.Request {
	return audit.Request{
		Subject:   "alice@example.com",
		Reason:    "scheduled maintenance",
		RequestID: id,
	}
}

func newTestService(t *testing.T) (*Service, *SQLStore, *audit.Log, func()) {
	t.Helper()
	dir := t.TempDir()
	store, err := OpenSQLStore(filepath.Join(dir, "keys.json"))
	if err != nil {
		t.Fatal(err)
	}
	log, err := audit.Open(filepath.Join(dir, "audit", "operations.jsonl"))
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	sealer, err := NewSealer([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	service := NewService(store, log, sealer)
	cleanup := func() {
		_ = log.Close()
		_ = store.Close()
	}
	return service, store, log, cleanup
}

func TestAllOperationsAreAudited(t *testing.T) {
	ctx := context.Background()
	service, _, log, cleanup := newTestService(t)
	defer cleanup()

	if _, err := service.CreateKey(ctx, testRequest("req-create"), CreateSpec{
		ID: "payments-signing", Name: "Payments signing key",
	}); err != nil {
		t.Fatal(err)
	}
	meta, err := service.ViewMetadata(ctx, testRequest("req-view"), "payments-signing")
	if err != nil {
		t.Fatal(err)
	}
	if len(meta.Versions) != 1 || meta.CurrentVersion != 1 {
		t.Fatalf("unexpected metadata: %+v", meta)
	}
	if strings.Contains(toJSON(t, meta), "sealed") || strings.Contains(toJSON(t, meta), "material") {
		t.Fatal("metadata exposed key material fields")
	}

	rotated, err := service.Rotate(ctx, testRequest("req-rotate"), "payments-signing")
	if err != nil {
		t.Fatal(err)
	}
	if rotated.PreviousVersion != 1 || rotated.CurrentVersion != 2 {
		t.Fatalf("unexpected rotation: %+v", rotated)
	}
	if _, err := service.Pause(ctx, testRequest("req-pause"), "payments-signing"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Rotate(ctx, testRequest("req-blocked"), "payments-signing"); !errors.Is(err, ErrKeyPaused) {
		t.Fatalf("paused rotate error = %v, want ErrKeyPaused", err)
	}
	rolledBack, err := service.Rollback(ctx, testRequest("req-rollback"), "payments-signing", 1)
	if err != nil {
		t.Fatal(err)
	}
	if rolledBack.CurrentVersion != 1 {
		t.Fatalf("rollback version = %d, want 1", rolledBack.CurrentVersion)
	}
	destroyed, err := service.Destroy(ctx, testRequest("req-destroy"), "payments-signing", 2)
	if err != nil {
		t.Fatal(err)
	}
	if destroyed.Destroyed != 1 {
		t.Fatalf("destroyed = %d, want 1", destroyed.Destroyed)
	}
	final, err := service.ViewMetadata(ctx, testRequest("req-final"), "payments-signing")
	if err != nil {
		t.Fatal(err)
	}
	if !final.Versions[1].Destroyed {
		t.Fatal("version 2 should be destroyed")
	}

	entries, err := log.Entries()
	if err != nil {
		t.Fatal(err)
	}
	wantActions := []string{
		audit.ActionCreateKey,
		audit.ActionViewMetadata,
		audit.ActionRotate,
		audit.ActionPause,
		audit.ActionRollback,
		audit.ActionDestroy,
		audit.ActionViewMetadata,
	}
	if len(entries) != len(wantActions) {
		t.Fatalf("audit entries = %d, want %d: %+v", len(entries), len(wantActions), entries)
	}
	for i, want := range wantActions {
		if entries[i].Action != want {
			t.Fatalf("entry %d action = %q, want %q", i, entries[i].Action, want)
		}
		if entries[i].Subject == "" || entries[i].Reason == "" || entries[i].RequestID == "" {
			t.Fatalf("entry %d lacks accountability fields: %+v", i, entries[i])
		}
	}
	if entries[2].Resource != "payments-signing" {
		t.Fatalf("rotation audit resource = %q", entries[2].Resource)
	}
}

func TestAuditFailurePreventsMutation(t *testing.T) {
	ctx := context.Background()
	service, store, _, cleanup := newTestService(t)
	defer cleanup()
	if _, err := service.CreateKey(ctx, testRequest("req-create"), CreateSpec{ID: "key-a"}); err != nil {
		t.Fatal(err)
	}
	before, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	service.audit = failingSink{}
	if _, err := service.Rotate(ctx, testRequest("req-rotate"), "key-a"); err == nil {
		t.Fatal("rotation succeeded without an audit record")
	}
	after, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := len(after.Keys["key-a"].Versions); got != len(before.Keys["key-a"].Versions) {
		t.Fatalf("versions after failed audit = %d, want %d", got, len(before.Keys["key-a"].Versions))
	}
}

func TestDestroyWholeKey(t *testing.T) {
	ctx := context.Background()
	service, store, _, cleanup := newTestService(t)
	defer cleanup()
	if _, err := service.CreateKey(ctx, testRequest("req-create"), CreateSpec{ID: "key-a"}); err != nil {
		t.Fatal(err)
	}
	result, err := service.Destroy(ctx, testRequest("req-destroy"), "key-a", 0)
	if err != nil {
		t.Fatal(err)
	}
	if result.Key.Status != StatusDestroyed || result.Key.CurrentVersion != 0 {
		t.Fatalf("unexpected destroy result: %+v", result.Key)
	}
	state, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, version := range state.Keys["key-a"].Versions {
		if !version.Destroyed || version.Sealed != "" {
			t.Fatalf("version was not fully destroyed: %+v", version)
		}
	}
	if _, err := service.Rollback(ctx, testRequest("req-rollback"), "key-a", 1); !errors.Is(err, ErrKeyDestroyed) {
		t.Fatalf("rollback after destroy error = %v, want ErrKeyDestroyed", err)
	}
}

func TestSQLFixturePersistsState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keys.json")
	store, err := OpenSQLStore(path)
	if err != nil {
		t.Fatal(err)
	}
	state, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	state.Keys["persisted"] = &Key{
		ID: "persisted", Name: "Persisted", Status: StatusActive,
		CurrentVersion: 1, NextVersion: 2,
	}
	if err := store.Save(state); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenSQLStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	loaded, err := reopened.Load()
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Keys["persisted"] == nil {
		t.Fatal("key state was not persisted")
	}
}

func toJSON(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
