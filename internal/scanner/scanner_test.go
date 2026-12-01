package scanner

import (
	"os"
	"path/filepath"
	"testing"

	"rotctl/internal/refs"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScanFindsStaleReferences(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "app", ".env"), "API_KEY=api-key-v2\nDEBUG=1\n")
	write(t, filepath.Join(root, "app", "config.yaml"), "key_id: api-key-v2\nreplicas: 2\n")
	write(t, filepath.Join(root, "systemd", "worker.service"), "[Service]\nEnvironment=KEY=api-key-v2\n")
	write(t, filepath.Join(root, "cron.d", "rotate"), "0 * * * * root /usr/bin/sync --key api-key-v2\n")
	write(t, filepath.Join(root, "notes.txt"), "api-key-v2 mentioned in docs, out of scope\n")
	write(t, filepath.Join(root, "bin", "blob.json"), "binary\x00with api-key-v2\n")
	write(t, filepath.Join(root, ".git", "config"), "api-key-v2\n")
	set := refs.New()
	if err := set.AddID("api-key-v2"); err != nil {
		t.Fatal(err)
	}
	cl, err := Scan(root, set, "api-key-v3")
	if err != nil {
		t.Fatal(err)
	}
	if len(cl.Items) != 4 {
		t.Fatalf("expected 4 items, got %d: %+v", len(cl.Items), cl.Items)
	}
	kinds := map[string]int{}
	for _, it := range cl.Items {
		kinds[it.Kind]++
		if it.Status != "pending" || it.ReplaceWith != "api-key-v3" || it.Matched != "api-key-v2" {
			t.Errorf("unexpected item: %+v", it)
		}
		if it.ID == "" {
			t.Errorf("item missing id: %+v", it)
		}
	}
	for _, want := range []string{"env", "config", "task"} {
		if kinds[want] == 0 {
			t.Errorf("no %s items found: %v", want, kinds)
		}
	}
	if kinds["task"] != 2 {
		t.Errorf("expected 2 task items (service + cron), got %d", kinds["task"])
	}
}

func TestScanMatchesKeyFileFingerprint(t *testing.T) {
	root := t.TempDir()
	keyFile := filepath.Join(root, "old.key")
	write(t, keyFile, "retired-secret-material")
	set := refs.New()
	if err := set.AddKeyFile(keyFile); err != nil {
		t.Fatal(err)
	}
	var fingerprint string
	for _, p := range set.Patterns() {
		if len(p) == 64 {
			fingerprint = p
		}
	}
	if fingerprint == "" {
		t.Fatal("no hex fingerprint registered")
	}
	write(t, filepath.Join(root, "deploy", ".env.prod"), "KEY_FP="+fingerprint+"\n")
	cl, err := Scan(root, set, "api-key-v3")
	if err != nil {
		t.Fatal(err)
	}
	if len(cl.Items) != 1 {
		t.Fatalf("expected 1 fingerprint item, got %d", len(cl.Items))
	}
}
