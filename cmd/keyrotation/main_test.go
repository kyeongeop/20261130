package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func runCLI(t *testing.T, dbPath string, args ...string) (int, bytes.Buffer, bytes.Buffer) {
	t.Helper()
	var out, errOut bytes.Buffer
	full := append([]string{"-db", dbPath}, args...)
	code := run(full, &out, &errOut)
	return code, out, errOut
}

func decodeRotation(t *testing.T, out bytes.Buffer) map[string]any {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
		t.Fatalf("decode output %q: %v", out.String(), err)
	}
	return payload
}

func rotationID(payload map[string]any) string {
	rot, _ := payload["rotation"].(map[string]any)
	id, _ := rot["ID"].(string)
	return id
}

func TestCLIRollbackWorkflowAcrossProcesses(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rotation.json")

	code, out, errOut := runCLI(t, dbPath, "start")
	if code != 0 {
		t.Fatalf("start code=%d err=%s", code, errOut.String())
	}
	id := rotationID(decodeRotation(t, out))
	if id == "" {
		t.Fatal("missing rotation id")
	}

	// Advance through the safe stages one process at a time.
	for _, stage := range []string{
		"dual_write", "rollout_new_key", "verify_all_services", "revoke_old_read",
	} {
		code, out, errOut = runCLI(t, dbPath, "advance", id)
		if code != 0 {
			t.Fatalf("advance to %s code=%d out=%s err=%s", stage, code, out.String(), errOut.String())
		}
		payload := decodeRotation(t, out)
		rot := payload["rotation"].(map[string]any)
		if rot["CurrentStage"] != stage {
			t.Fatalf("stage = %v, want %s", rot["CurrentStage"], stage)
		}
	}

	// Operator rollback before destruction must succeed and reopen old reads.
	code, out, errOut = runCLI(t, dbPath, "rollback", id)
	if code != 0 {
		t.Fatalf("rollback code=%d out=%s err=%s", code, out.String(), errOut.String())
	}
	payload := decodeRotation(t, out)
	rot := payload["rotation"].(map[string]any)
	if rot["Status"] != "rolled_back" {
		t.Fatalf("status = %v, want rolled_back", rot["Status"])
	}
	keys := payload["keys"].([]any)
	oldKey := keys[0].(map[string]any)
	if oldKey["read_open"] != true || oldKey["active"] != true {
		t.Fatalf("old key not restored: %+v", oldKey)
	}

	// The journal must contain the rollback audit trail.
	code, out, errOut = runCLI(t, dbPath, "journal", id)
	if code != 0 {
		t.Fatalf("journal code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "rollback_complete") {
		t.Fatalf("journal missing rollback_complete: %s", out.String())
	}
}

func TestCLIManualRecoveryBlock(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "blocked.json")
	code, out, _ := runCLI(t, dbPath, "start")
	if code != 0 {
		t.Fatal(out.String())
	}
	id := rotationID(decodeRotation(t, out))

	// Drive the rotation all the way into the destruction stage.
	for range []int{1, 2, 3, 4, 5} {
		code, out, _ = runCLI(t, dbPath, "advance", id)
		if code != 0 {
			t.Fatalf("advance failed: %s", out.String())
		}
	}
	payload := decodeRotation(t, out)
	rot := payload["rotation"].(map[string]any)
	if rot["CurrentStage"] != "destroy_old_key" {
		t.Fatalf("stage = %v, want destroy_old_key", rot["CurrentStage"])
	}

	// Rollback must now be blocked and point at the manual recovery flow.
	code, out, _ = runCLI(t, dbPath, "rollback", id)
	if code != 1 {
		t.Fatalf("rollback code = %d, want 1", code)
	}
	blocked := decodeRotation(t, out)
	if blocked["blocked"] != true {
		t.Fatalf("expected blocked payload: %s", out.String())
	}

	// The recovery task exists and can be resolved by an operator.
	code, out, _ = runCLI(t, dbPath, "recovery", id)
	if code != 0 {
		t.Fatalf("recovery code=%d out=%s", code, out.String())
	}
	task := decodeRotation(t, out)
	if task["Resolved"] != false {
		t.Fatalf("task should start unresolved: %+v", task)
	}
	code, out, _ = runCLI(t, dbPath, "recovery", id, "resolve", "backup restored")
	if code != 0 {
		t.Fatalf("resolve code=%d out=%s", code, out.String())
	}
	resolved := decodeRotation(t, out)
	if resolved["Resolved"] != true {
		t.Fatalf("task not resolved: %+v", resolved)
	}
}

func TestCLIUnknownCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	code := run([]string{"nope"}, &out, &errOut)
	if code != 2 {
		t.Fatalf("code = %d, want 2", code)
	}
}

func TestCLIFlagAfterVerb(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "after.json")
	var out, errOut bytes.Buffer
	code := run([]string{"start", "-db", dbPath}, &out, &errOut)
	if code != 0 {
		t.Fatalf("code=%d err=%s", code, errOut.String())
	}
	if rotationID(decodeRotation(t, out)) == "" {
		t.Fatal("missing rotation id with flag after verb")
	}
}
