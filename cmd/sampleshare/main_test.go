package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRunExportSuccessAndSemanticChange(t *testing.T) {
	dir := t.TempDir()
	policy := filepath.Join(dir, "policy.json")
	input := filepath.Join(dir, "samples.json")
	output := filepath.Join(dir, "shared.json")
	report := filepath.Join(dir, "report.json")
	writeFile(t, policy, `{"token_masks":[{"id":"token","path":"auth.token","keep_prefix":2,"keep_suffix":2}]}`)
	writeFile(t, input, `{
		"rules": [{"id": "r", "matchers": [{"path": "event.message", "op": "contains", "value": "login"}]}],
		"samples": [{"id": "s1", "rule_id": "r", "expected_match": true, "data": {
			"auth": {"token": "tok_secret"},
			"event": {"message": "login failed"}
		}}]
	}`)
	code := run([]string{"export", "-policy", policy, "-input", input, "-output", output, "-report", report})
	if code != 0 {
		t.Fatalf("unexpected exit code %d", code)
	}
	if _, err := os.Stat(output); err != nil {
		t.Fatal(err)
	}

	badPolicy := filepath.Join(dir, "bad-policy.json")
	writeFile(t, badPolicy, `{"field_replacements":[{"id":"drop","path":"event.message","replacement":"[X]"}]}`)
	code = run([]string{"export", "-policy", badPolicy, "-input", input, "-output", output, "-report", report})
	if code != 2 {
		t.Fatalf("expected semantic-change exit code 2, got %d", code)
	}
}

func TestRunUnknownCommand(t *testing.T) {
	if code := run([]string{"unknown"}); code != 1 {
		t.Fatalf("unexpected exit code %d", code)
	}
}

func writeFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}
