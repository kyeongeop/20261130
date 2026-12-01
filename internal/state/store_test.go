package state

import (
	"path/filepath"
	"testing"

	"rotctl/internal/checklist"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestTransitionGuardBlocksAutoReactivation(t *testing.T) {
	s := open(t)
	if err := s.EnsureKey("api-key-v2", StateActive); err != nil {
		t.Fatal(err)
	}
	for _, to := range []string{StateDeactivating, StateDeactivated, StateRetired} {
		if err := s.TransitionKey("api-key-v2", to, false); err != nil {
			t.Fatalf("forward transition to %s: %v", to, err)
		}
	}
	if err := s.TransitionKey("api-key-v2", StateActive, false); err == nil {
		t.Fatal("backward transition without force must be rejected")
	}
	got, err := s.KeyState("api-key-v2")
	if err != nil {
		t.Fatal(err)
	}
	if got != StateRetired {
		t.Fatalf("state changed after rejected transition: %s", got)
	}
	if err := s.TransitionKey("api-key-v2", StateActive, true); err != nil {
		t.Fatalf("forced manual reactivation should be allowed: %v", err)
	}
}

func TestItemLifecycleRoundTrip(t *testing.T) {
	s := open(t)
	it := checklist.Item{
		ID: "item-1", File: "/x/.env", Line: 3, Kind: "env",
		Matched: "api-key-v2", Status: checklist.StatusPending,
	}
	if err := s.RecordItem(it); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkItem("item-1", checklist.StatusFailed, "read: boom"); err != nil {
		t.Fatal(err)
	}
	summary, err := s.Summary()
	if err != nil {
		t.Fatal(err)
	}
	if summary[checklist.StatusFailed] != 1 {
		t.Fatalf("expected 1 failed item, got %v", summary)
	}
}

func TestReopenPersistsState(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.EnsureKey("api-key-v2", StateDeactivated); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	got, err := s2.KeyState("api-key-v2")
	if err != nil {
		t.Fatal(err)
	}
	if got != StateDeactivated {
		t.Fatalf("expected deactivated after reopen, got %s", got)
	}
}
