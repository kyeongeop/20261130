package audit

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func request(id string) Request {
	return Request{Subject: "operator@example.com", Reason: "monthly rotation", RequestID: id}
}

func TestAppendOnlyPrefixAndChain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit", "operations.jsonl")
	log, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	first, err := log.Append(request("req-1"), Entry{
		Action:   ActionViewMetadata,
		Resource: "key/payments",
	})
	if err != nil {
		t.Fatal(err)
	}
	if first.Sequence != 1 || first.PreviousHash != "" || first.Hash == "" {
		t.Fatalf("unexpected first entry: %+v", first)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := log.Append(request("req-2"), Entry{
		Action:   ActionRotate,
		Resource: "key/payments",
	}); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(after), string(before)) {
		t.Fatal("append changed the existing audit prefix")
	}
	entries, err := log.Entries()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[1].PreviousHash != entries[0].Hash {
		t.Fatalf("unexpected entries: %+v", entries)
	}
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("audit mode = %o, want 600", info.Mode().Perm())
	}
}

func TestRequiredAccountabilityFields(t *testing.T) {
	log, err := Open(filepath.Join(t.TempDir(), "audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	cases := []Request{
		{Subject: "", Reason: "x", RequestID: "id"},
		{Subject: "s", Reason: " ", RequestID: "id"},
		{Subject: "s", Reason: "x", RequestID: ""},
	}
	for _, req := range cases {
		_, err := log.Append(req, Entry{Action: ActionPause, Resource: "key/k"})
		if !errors.Is(err, ErrInvalidEntry) {
			t.Fatalf("Append(%+v) error = %v, want ErrInvalidEntry", req, err)
		}
	}
	entries, err := log.Entries()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("invalid requests wrote %d entries", len(entries))
	}
}

func TestTamperDetection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	log, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := log.Append(request("req-1"), Entry{
		Action:   ActionDestroy,
		Resource: "key/old",
		Details:  map[string]any{"version": 1},
	}); err != nil {
		t.Fatal(err)
	}
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.Replace(string(data), `"reason":"monthly rotation"`, `"reason":"changed later"`, 1)
	if tampered == string(data) {
		t.Fatal("test could not locate reason field")
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(tampered), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadAll(path); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("ReadAll error = %v, want ErrIntegrity", err)
	}
	if _, err := Open(path); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("Open error = %v, want ErrIntegrity", err)
	}
}

func TestReopenContinuesSequence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	log, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := log.Append(request("req-1"), Entry{Action: ActionPause, Resource: "key/k"}); err != nil {
		t.Fatal(err)
	}
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	log, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	second, err := log.Append(request("req-2"), Entry{Action: ActionRollback, Resource: "key/k"})
	if err != nil {
		t.Fatal(err)
	}
	if second.Sequence != 2 {
		t.Fatalf("sequence = %d, want 2", second.Sequence)
	}
}

func TestTruncationIsDetected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	log, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"req-1", "req-2"} {
		if _, err := log.Append(request(id), Entry{Action: ActionRotate, Resource: "key/k"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Fatalf("lines = %d, want 2", len(lines))
	}
	truncated := lines[0] + "\n"
	if err := os.WriteFile(path, []byte(truncated), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadAll(path); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("ReadAll after truncation error = %v, want ErrIntegrity", err)
	}
}

func TestConcurrentAppendKeepsOneChain(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	log, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	const writers = 20
	var wg sync.WaitGroup
	errs := make(chan error, writers)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			_, err := log.Append(request("req-concurrent"), Entry{
				Action:   ActionPause,
				Resource: "key/k",
				Details:  map[string]any{"worker": n},
			})
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	entries, err := log.Entries()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != writers {
		t.Fatalf("entries = %d, want %d", len(entries), writers)
	}
	for i, entry := range entries {
		if entry.Sequence != uint64(i+1) {
			t.Fatalf("entry %d sequence = %d", i, entry.Sequence)
		}
	}
}
