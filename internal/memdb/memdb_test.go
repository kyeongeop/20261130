package memdb

import (
	"database/sql"
	"testing"
)

func TestDriverRegisteredAndExecutesInventoryQueries(t *testing.T) {
	db, err := Open("memdb-direct-test")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	found := false
	for _, name := range sql.Drivers() {
		if name == driverName {
			found = true
		}
	}
	if !found {
		t.Fatalf("driver %q was not registered", driverName)
	}

	if err := db.Ping(); err != nil {
		t.Fatalf("ping: %v", err)
	}
	if _, err := db.Exec("CREATE TABLE key_inventory (id TEXT)"); err != nil {
		t.Fatalf("create table: %v", err)
	}

	values := []any{
		"id-1", "svc", "key-1", "purpose", "HMAC-SHA256", 2,
		"owner", "prod", "SHA256:abcdef123456", "2026-12-01 08:00:00 UTC",
		"2026-12-01 08:00:00 UTC",
	}
	if _, err := db.Exec(`INSERT OR REPLACE INTO key_inventory
		(id, service, key_id, purpose, algorithm, version, owner, environment,
		 fingerprint, last_accessed, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, values...); err != nil {
		t.Fatalf("insert: %v", err)
	}

	rows, err := db.Query(
		`SELECT id, service, key_id, purpose, algorithm, version, owner,
		        environment, fingerprint, last_accessed, updated_at
		 FROM key_inventory`)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	count := 0
	for rows.Next() {
		var (
			id, service, keyID, purpose, algorithm, owner, environment string
			version                                                    int
			fingerprint, lastAccessed, updatedAt                       string
		)
		if err := rows.Scan(&id, &service, &keyID, &purpose, &algorithm,
			&version, &owner, &environment, &fingerprint, &lastAccessed,
			&updatedAt); err != nil {
			t.Fatalf("scan: %v", err)
		}
		if id != "id-1" || fingerprint != "SHA256:abcdef123456" || version != 2 {
			t.Fatalf("unexpected row: %s %s %d", id, fingerprint, version)
		}
		count++
	}
	rows.Close()
	if count != 1 {
		t.Fatalf("expected 1 row, got %d", count)
	}

	var single string
	var version int
	err = db.QueryRow(
		`SELECT id, service, key_id, purpose, algorithm, version, owner,
		        environment, fingerprint, last_accessed, updated_at
		 FROM key_inventory WHERE id = ?`, "id-1").Scan(
		&single, &single, &single, &single, &single, &version, &single,
		&single, &single, &single, &single)
	if err != nil {
		t.Fatalf("query row: %v", err)
	}

	result, err := db.Exec(
		"UPDATE key_inventory SET last_accessed = ? WHERE id = ?",
		"2026-12-01 09:00:00 UTC", "id-1")
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if n, _ := result.RowsAffected(); n != 1 {
		t.Fatalf("expected 1 affected row, got %d", n)
	}

	if _, err := db.Exec("DELETE FROM key_inventory WHERE id = ?", "id-1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if remaining, _ := db.Query(
		`SELECT id, service, key_id, purpose, algorithm, version, owner,
		        environment, fingerprint, last_accessed, updated_at
		 FROM key_inventory`); remaining != nil {
		defer remaining.Close()
		if remaining.Next() {
			t.Fatal("row still present after delete")
		}
	}
}
