package store_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ruleplatform/artifact"
	"ruleplatform/compiler"
	"ruleplatform/store"
)

func schema() *compiler.Schema {
	return &compiler.Schema{
		Name: "payment_event",
		Fields: []compiler.Field{
			{Name: "amount", Type: compiler.TypeNumber},
			{Name: "currency", Type: compiler.TypeString},
			{Name: "country", Type: compiler.TypeString},
			{Name: "is_guest", Type: compiler.TypeBool},
		},
	}
}

const goodRule = `rule good uses "payment_event" {
  when event.amount > 1000 {
    emit "high value"
  }
}`

const brokenRule = `rule broken uses "payment_event" {
  when event.amount > {
    emit "missing operand"
  }
}`

func TestFailedCompileKeepsLastGoodArtifact(t *testing.T) {
	dir := t.TempDir()
	storage := store.New(dir)
	schemas := map[string]*compiler.Schema{"payment_event": schema()}

	first, err := compiler.Save(goodRule, schemas, storage)
	if err != nil || !first.Successful() {
		t.Fatalf("first save failed: %v %+v", err, first.Diagnostics)
	}
	original, err := storage.LoadArtifact()
	if err != nil {
		t.Fatalf("load artifact: %v", err)
	}
	if original.Version != 1 {
		t.Fatalf("first version = %d, want 1", original.Version)
	}

	second, err := compiler.Save(brokenRule, schemas, storage)
	if err != nil {
		t.Fatalf("broken save returned error: %v", err)
	}
	if second.Successful() {
		t.Fatal("broken rule must not compile")
	}

	current, err := storage.LoadArtifact()
	if err != nil {
		t.Fatalf("artifact disappeared after failed save: %v", err)
	}
	if current.Version != original.Version || current.RuleName != "good" {
		t.Fatalf("runnable artifact changed: %+v", current)
	}

	draft, err := storage.LoadDraft()
	if err != nil || draft != brokenRule {
		t.Fatalf("draft should retain the broken source, got %q", draft)
	}
}

func TestSuccessfulSaveBumpsVersionAndBacksUp(t *testing.T) {
	dir := t.TempDir()
	storage := store.New(dir)
	schemas := map[string]*compiler.Schema{"payment_event": schema()}

	if _, err := compiler.Save(goodRule, schemas, storage); err != nil {
		t.Fatal(err)
	}
	next := `rule good uses "payment_event" {
  when event.amount > 2000 {
    emit "higher value"
  }
}`
	result, err := compiler.Save(next, schemas, storage)
	if err != nil || !result.Successful() {
		t.Fatalf("second save failed: %v %+v", err, result.Diagnostics)
	}
	current, _ := storage.LoadArtifact()
	if current.Version != 2 {
		t.Fatalf("version = %d, want 2", current.Version)
	}
	backupData, err := os.ReadFile(filepath.Join(dir, store.BackupName))
	if err != nil {
		t.Fatalf("backup missing: %v", err)
	}
	var backup artifact.Artifact
	if err := json.Unmarshal(backupData, &backup); err != nil {
		t.Fatalf("decode backup: %v", err)
	}
	if backup.Version != 1 {
		t.Fatalf("backup version = %d, want 1", backup.Version)
	}
}

func TestAtomicWriteLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	storage := store.New(dir)
	if err := storage.SaveDraft("rule x {}"); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".tmp-") {
			t.Fatalf("temp file left behind: %s", entry.Name())
		}
	}
}
