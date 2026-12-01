package store

import (
	"path/filepath"
	"testing"

	"secretrotation/internal/model"
)

func TestInsertQueryAndDedup(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "evidence.json"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()

	ev := model.Evidence{
		ID:          "ev-1",
		Source:      model.SourceConfig,
		Origin:      "config/prod.yaml",
		Service:     "api-gateway",
		Secret:      "master-signing-key",
		Usage:       model.UsageDirect,
		Fingerprint: "fp-1",
		Action:      "config:read",
	}
	stored, err := st.AddEvidence(ev)
	if err != nil || !stored {
		t.Fatalf("first insert stored=%v err=%v", stored, err)
	}
	duplicate := ev
	stored, err = st.AddEvidence(duplicate)
	if err != nil || stored {
		t.Fatalf("duplicate should be skipped, stored=%v err=%v", stored, err)
	}

	other := ev
	other.ID = "ev-2"
	other.Fingerprint = "fp-2"
	if stored, err = st.AddEvidence(other); err != nil || !stored {
		t.Fatalf("distinct evidence stored=%v err=%v", stored, err)
	}

	all, err := st.AllEvidence()
	if err != nil || len(all) != 2 {
		t.Fatalf("all evidence = %d, err=%v", len(all), err)
	}
	forService, err := st.EvidenceForService("api-gateway")
	if err != nil || len(forService) != 2 {
		t.Fatalf("service evidence = %d, err=%v", len(forService), err)
	}
	forSecret, err := st.EvidenceForSecret("master-signing-key")
	if err != nil || len(forSecret) != 2 {
		t.Fatalf("secret evidence = %d, err=%v", len(forSecret), err)
	}

	if err := st.Reset(); err != nil {
		t.Fatalf("reset: %v", err)
	}
	all, _ = st.AllEvidence()
	if len(all) != 0 {
		t.Fatalf("store not empty after reset: %d", len(all))
	}
}

func TestPersistenceAcrossHandles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "evidence.json")
	st, err := Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	ev := model.Evidence{
		ID: "ev-x", Source: model.SourceRuntime, Service: "billing",
		Secret: "k", Usage: model.UsageCache, Fingerprint: "fp-x",
	}
	if _, err := st.AddEvidence(ev); err != nil {
		t.Fatalf("add: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()
	all, err := reopened.AllEvidence()
	if err != nil || len(all) != 1 || all[0].ID != "ev-x" {
		t.Fatalf("persisted evidence mismatch: %+v err=%v", all, err)
	}
}
