package filedb

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestPreparedStatementsThroughDatabaseSQL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db.json")
	db, err := sql.Open("filedb", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	insert, err := db.Prepare(
		"INSERT INTO evidence (id, source, origin, observed_at, service, secret, action, usage, payload) " +
			"VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)")
	if err != nil {
		t.Fatalf("prepare insert: %v", err)
	}
	defer insert.Close()
	for _, id := range []string{"a", "b"} {
		if _, err := insert.Exec(id, "config", "origin", "now", "svc", "k", "read", "direct", "{}"); err != nil {
			t.Fatalf("exec insert %s: %v", id, err)
		}
	}

	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM evidence WHERE service = ?", "svc").Scan(&count); err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 2 {
		t.Fatalf("count = %d, want 2", count)
	}

	rows, err := db.Query(
		"SELECT id, secret FROM evidence WHERE service = ? AND usage = ?", "svc", "direct")
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	var ids []string
	for rows.Next() {
		var id, secret string
		if err := rows.Scan(&id, &secret); err != nil {
			t.Fatalf("scan: %v", err)
		}
		ids = append(ids, id)
		if secret != "k" {
			t.Fatalf("secret = %q", secret)
		}
	}
	rows.Close()
	if len(ids) != 2 {
		t.Fatalf("selected ids = %v", ids)
	}

	res, err := db.Exec("DELETE FROM evidence WHERE id = ?", "a")
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	affected, err := res.RowsAffected()
	if err != nil || affected != 1 {
		t.Fatalf("delete affected = %d err=%v", affected, err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM evidence").Scan(&count); err != nil {
		t.Fatalf("recount: %v", err)
	}
	if count != 1 {
		t.Fatalf("count after delete = %d, want 1", count)
	}
}

func TestRejectsUnknownColumn(t *testing.T) {
	db, err := sql.Open("filedb", filepath.Join(t.TempDir(), "db.json"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		t.Fatalf("ping: %v", err)
	}
	if _, err := db.Query("SELECT bogus FROM evidence"); err == nil {
		t.Fatal("expected error for unknown column")
	}
}
