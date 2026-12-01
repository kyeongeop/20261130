package inventory

import (
	"database/sql"
	"testing"
	"time"

	"keyrotator/internal/memdb"
)

func TestRepositoryUpsertGetTouchDelete(t *testing.T) {
	db, err := memdb.Open("inventory-test-" + t.Name())
	if err != nil {
		t.Fatalf("open memdb: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	repo, err := NewRepository(db)
	if err != nil {
		t.Fatalf("new repository: %v", err)
	}

	now := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	record := KeyRecord{
		ID: "abc123", Service: "svc", KeyID: "key-1", Purpose: "签名",
		Algorithm: "HMAC-SHA256", Version: 2, Owner: "owner@example.com",
		Environment: "production", Fingerprint: "SHA256:deadbeefcafe",
		LastAccessed: now, UpdatedAt: now,
	}

	if err := repo.Upsert(record); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	if err := repo.Upsert(record); err != nil {
		t.Fatalf("second upsert: %v", err)
	}

	listed, err := repo.List()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(listed) != 1 {
		t.Fatalf("upsert should replace, got %d rows", len(listed))
	}

	got, err := repo.Get(record.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Algorithm != record.Algorithm || got.Version != record.Version ||
		got.Fingerprint != record.Fingerprint {
		t.Fatalf("stored record mismatch: %+v", got)
	}
	if !got.LastAccessed.Equal(now) {
		t.Fatalf("timestamp round-trip failed: %v", got.LastAccessed)
	}

	newAccess := now.Add(time.Hour).Format(timeLayout)
	if err := repo.TouchLastAccessed(record.ID, newAccess); err != nil {
		t.Fatalf("touch: %v", err)
	}
	touched, err := repo.Get(record.ID)
	if err != nil {
		t.Fatalf("get after touch: %v", err)
	}
	if touched.LastAccessed.Equal(now) {
		t.Fatal("last accessed time was not updated")
	}

	if err := repo.TouchLastAccessed("missing", newAccess); err != sql.ErrNoRows {
		t.Fatalf("expected sql.ErrNoRows, got %v", err)
	}

	if err := repo.Delete(record.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if remaining, err := repo.List(); err != nil || len(remaining) != 0 {
		t.Fatalf("expected empty inventory, got %v / %d", err, len(remaining))
	}
}
