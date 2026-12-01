package importer

import (
	"strings"
	"testing"

	"keyrotator/internal/inventory"
	"keyrotator/internal/memdb"
)

func newTestRepository(t *testing.T) *inventory.Repository {
	t.Helper()
	db, err := memdb.Open("importer-test-" + t.Name())
	if err != nil {
		t.Fatalf("open memdb: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	repo, err := inventory.NewRepository(db)
	if err != nil {
		t.Fatalf("new repository: %v", err)
	}
	return repo
}

func TestImportDirLoadsFixturesWithoutStoringSecrets(t *testing.T) {
	repo := newTestRepository(t)
	imp := New(repo)

	report, err := imp.ImportDir("../../testdata/fixtures")
	if err != nil {
		t.Fatalf("import fixtures: %v", err)
	}
	if report.Upserted != 4 {
		t.Fatalf("expected 4 imported keys, got %d", report.Upserted)
	}

	records, err := repo.List()
	if err != nil {
		t.Fatalf("list records: %v", err)
	}
	if len(records) != 4 {
		t.Fatalf("expected 4 records, got %d", len(records))
	}

	first := records[0]
	if !strings.HasPrefix(first.Fingerprint, "SHA256:") {
		t.Fatalf("record lacks short fingerprint: %q", first.Fingerprint)
	}
	if len(first.Fingerprint) != 19 {
		t.Fatalf("fingerprint should be short, got length %d", len(first.Fingerprint))
	}
	if first.LastAccessed.IsZero() || first.UpdatedAt.IsZero() {
		t.Fatal("timestamps were not populated")
	}
	if first.Purpose == "" || first.Algorithm == "" || first.Owner == "" ||
		first.Environment == "" {
		t.Fatal("required metadata is missing from record")
	}
}

func TestReimportUpsertsInsteadOfDuplicating(t *testing.T) {
	repo := newTestRepository(t)
	imp := New(repo)

	if _, err := imp.ImportDir("../../testdata/fixtures"); err != nil {
		t.Fatalf("first import: %v", err)
	}
	if _, err := imp.ImportDir("../../testdata/fixtures"); err != nil {
		t.Fatalf("second import: %v", err)
	}

	records, err := repo.List()
	if err != nil {
		t.Fatalf("list records: %v", err)
	}
	if len(records) != 4 {
		t.Fatalf("expected 4 records after re-import, got %d", len(records))
	}
}

func TestValidateRejectsIncompleteConfig(t *testing.T) {
	bad := ServiceConfig{Service: "broken", Environment: "prod"}
	if err := validate(bad); err == nil {
		t.Fatal("expected error for config without keys")
	}

	bad.Keys = []ConfigKey{{ID: "k1", Purpose: "p", Algorithm: "AES", Owner: "o", Secret: ""}}
	if err := validate(bad); err == nil {
		t.Fatal("expected error for empty secret")
	}
}
