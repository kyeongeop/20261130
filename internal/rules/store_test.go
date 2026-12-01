package rules

import (
	"errors"
	"path/filepath"
	"testing"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rules.json")
	store, err := NewStore(path)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	return store
}

func TestSaveDraftWithErrorsKeepsActiveUntouched(t *testing.T) {
	store := newTestStore(t)
	before := store.ActiveRules()

	bad := baseRule("bad", 10)
	bad.FieldPath = "broken..path"
	report, err := store.SaveDraft([]Rule{bad})
	if err != nil {
		t.Fatalf("SaveDraft error: %v", err)
	}
	if report.Publishable {
		t.Fatal("broken draft must validate as non-publishable")
	}

	active := store.ActiveRules()
	if len(active) != len(before) {
		t.Fatalf("active version changed by invalid draft: %d vs %d", len(active), len(before))
	}

	_, err = store.Publish("bad release")
	if !errors.Is(err, ErrNotPublishable) {
		t.Fatalf("expected ErrNotPublishable, got %v", err)
	}
	if store.State().ActiveVer != 1 {
		t.Fatal("active version must not advance when publish is rejected")
	}
}

func TestPublishHealthyDraftAndRollback(t *testing.T) {
	store := newTestStore(t)
	healthy := []Rule{baseRule("new", 50)}

	report, err := store.SaveDraft(healthy)
	if err != nil || !report.Publishable {
		t.Fatalf("SaveDraft failed: err=%v report=%+v", err, report)
	}
	publishReport, err := store.Publish("新规则上线")
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if !publishReport.Publishable || store.State().ActiveVer != 2 {
		t.Fatalf("publish did not advance version: %+v", store.State())
	}

	rollbackReport, err := store.Rollback(1)
	if err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if !rollbackReport.Publishable {
		t.Fatal("snapshot rollback must be publishable")
	}
	state := store.State()
	if state.ActiveVer != 1 || len(state.Active) == 1 && state.Active[0].ID != "r-phone" {
		t.Fatalf("rollback did not restore v1: %+v", state.Active)
	}
}

func TestReloadPersistsState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rules.json")
	store, err := NewStore(path)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	healthy := []Rule{baseRule("persisted", 5)}
	if _, err := store.SaveDraft(healthy); err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}
	if _, err := store.Publish("persist"); err != nil {
		t.Fatalf("Publish: %v", err)
	}

	reloaded, err := NewStore(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	state := reloaded.State()
	if state.ActiveVer != 2 || len(state.Active) != 1 || state.Active[0].ID != "persisted" {
		t.Fatalf("reloaded state mismatch: %+v", state)
	}
}
