package executor

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rotctl/internal/checklist"
	"rotctl/internal/state"
)

func setup(t *testing.T) (*Executor, *state.Store) {
	t.Helper()
	store, err := state.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return &Executor{Store: store}, store
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestApplySuccessDeactivatesOldKey(t *testing.T) {
	ex, store := setup(t)
	env := filepath.Join(t.TempDir(), ".env")
	writeFile(t, env, "API_KEY=api-key-v2\nDEBUG=1\n")
	cl := &checklist.Checklist{
		OldKeys: []string{"api-key-v2"},
		NewKey:  "api-key-v3",
		Items: []checklist.Item{{
			ID: "i1", File: env, Line: 1, Kind: "env",
			Matched: "api-key-v2", Action: "replace",
			ReplaceWith: "api-key-v3", Status: checklist.StatusPending,
		}},
	}
	res, err := ex.Apply(cl)
	if err != nil {
		t.Fatal(err)
	}
	if res.Done != 1 {
		t.Fatalf("expected 1 done, got %+v", res)
	}
	data, _ := os.ReadFile(env)
	if !strings.Contains(string(data), "API_KEY=api-key-v3") {
		t.Fatalf("file not rewritten: %q", data)
	}
	if _, err := os.Stat(env + ".rotbak"); err != nil {
		t.Fatalf("backup missing: %v", err)
	}
	keyState, err := store.KeyState("api-key-v2")
	if err != nil {
		t.Fatal(err)
	}
	if keyState != state.StateDeactivated {
		t.Fatalf("old key should be deactivated, got %s", keyState)
	}
}

// TestFailureNeverReactivatesOldKey is the core safety invariant: a failed
// cleanup item must leave the old key in a deactivated-forward state and
// must surface ErrIncomplete for manual follow-up.
func TestFailureNeverReactivatesOldKey(t *testing.T) {
	ex, store := setup(t)
	missing := filepath.Join(t.TempDir(), "gone.env")
	cl := &checklist.Checklist{
		OldKeys: []string{"api-key-v2"},
		NewKey:  "api-key-v3",
		Items: []checklist.Item{{
			ID: "i1", File: missing, Line: 1, Kind: "env",
			Matched: "api-key-v2", Action: "replace",
			ReplaceWith: "api-key-v3", Status: checklist.StatusPending,
		}},
	}
	res, err := ex.Apply(cl)
	if !errors.Is(err, ErrIncomplete) {
		t.Fatalf("expected ErrIncomplete, got %v", err)
	}
	if res.Failed != 1 {
		t.Fatalf("expected 1 failed, got %+v", res)
	}
	keyState, kerr := store.KeyState("api-key-v2")
	if kerr != nil {
		t.Fatal(kerr)
	}
	if keyState == state.StateActive {
		t.Fatal("SAFETY VIOLATION: failed cleanup reactivated the old key")
	}
	if keyState != state.StateDeactivating {
		t.Fatalf("old key should remain deactivating, got %s", keyState)
	}
	if cl.Items[0].Status != checklist.StatusFailed || cl.Items[0].Error == "" {
		t.Fatalf("item should be marked failed with error: %+v", cl.Items[0])
	}
}

func TestDriftDetection(t *testing.T) {
	ex, _ := setup(t)
	env := filepath.Join(t.TempDir(), ".env")
	writeFile(t, env, "API_KEY=someone-else-changed-this\n")
	cl := &checklist.Checklist{
		OldKeys: []string{"api-key-v2"},
		NewKey:  "api-key-v3",
		Items: []checklist.Item{{
			ID: "i1", File: env, Line: 1, Kind: "env",
			Matched: "api-key-v2", Action: "replace",
			ReplaceWith: "api-key-v3", Status: checklist.StatusPending,
		}},
	}
	res, err := ex.Apply(cl)
	if !errors.Is(err, ErrIncomplete) {
		t.Fatalf("expected ErrIncomplete, got %v", err)
	}
	if res.Drifted != 1 {
		t.Fatalf("expected 1 drifted, got %+v", res)
	}
	data, _ := os.ReadFile(env)
	if !strings.Contains(string(data), "someone-else-changed-this") {
		t.Fatal("drifted file must not be modified")
	}
}
