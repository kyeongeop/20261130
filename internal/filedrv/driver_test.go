package filedrv_test

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "keyconsole/internal/filedrv"
)

func openDB(t *testing.T) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "db.json")
	db, err := sql.Open("keyfile", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestCRUDAndPersistence(t *testing.T) {
	db := openDB(t)

	if _, err := db.Exec(`CREATE TABLE widgets (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT, age INTEGER)`); err != nil {
		t.Fatalf("create: %v", err)
	}

	res, err := db.Exec(`INSERT INTO widgets (name, age) VALUES (?, ?)`, "alpha", 7)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil || id != 1 {
		t.Fatalf("last insert id = %d, err=%v", id, err)
	}

	var name string
	var age int64
	err = db.QueryRow(`SELECT name, age FROM widgets WHERE id = ?`, id).Scan(&name, &age)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if name != "alpha" || age != 7 {
		t.Fatalf("row = (%s,%d)", name, age)
	}

	if _, err := db.Exec(`UPDATE widgets SET age = ? WHERE id = ?`, 9, id); err != nil {
		t.Fatalf("update: %v", err)
	}
	err = db.QueryRow(`SELECT age FROM widgets WHERE id = ?`, id).Scan(&age)
	if err != nil || age != 9 {
		t.Fatalf("after update age=%d err=%v", age, err)
	}

	rows, err := db.Query(`SELECT id FROM widgets ORDER BY id DESC`)
	if err != nil {
		t.Fatalf("select: %v", err)
	}
	var ids []int64
	for rows.Next() {
		var n int64
		if err := rows.Scan(&n); err != nil {
			t.Fatalf("scan: %v", err)
		}
		ids = append(ids, n)
	}
	rows.Close()
	if len(ids) != 1 || ids[0] != 1 {
		t.Fatalf("ids = %v", ids)
	}

	if _, err := db.Exec(`DELETE FROM widgets WHERE id = ?`, id); err != nil {
		t.Fatalf("delete: %v", err)
	}
	var count int
	err = db.QueryRow(`SELECT id FROM widgets WHERE id = ?`, id).Scan(new(int64))
	if err != sql.ErrNoRows {
		t.Fatalf("expected no rows after delete, got %v", err)
	}
	_ = count
}

func TestTransactionRollback(t *testing.T) {
	db := openDB(t)
	if _, err := db.Exec(`CREATE TABLE items (id INTEGER PRIMARY KEY AUTOINCREMENT, label TEXT)`); err != nil {
		t.Fatalf("create: %v", err)
	}

	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := tx.Exec(`INSERT INTO items (label) VALUES (?)`, "temp"); err != nil {
		t.Fatalf("insert in tx: %v", err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}

	var n int64
	err = db.QueryRow(`SELECT id FROM items WHERE label = ?`, "temp").Scan(&n)
	if err != sql.ErrNoRows {
		t.Fatalf("rollback did not remove row, err=%v", err)
	}

	tx2, err := db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := tx2.Exec(`INSERT INTO items (label) VALUES (?)`, "kept"); err != nil {
		t.Fatalf("insert in tx: %v", err)
	}
	if err := tx2.Commit(); err != nil {
		t.Fatalf("commit: %v", err)
	}
	err = db.QueryRow(`SELECT id FROM items WHERE label = ?`, "kept").Scan(&n)
	if err != nil {
		t.Fatalf("committed row missing: %v", err)
	}
}

func TestWhereMatchSurvivesReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "persist.json")

	db1, err := sql.Open("keyfile", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := db1.Exec(`CREATE TABLE nums (id INTEGER PRIMARY KEY AUTOINCREMENT, label TEXT)`); err != nil {
		t.Fatalf("create: %v", err)
	}
	res, err := db1.Exec(`INSERT INTO nums (label) VALUES (?)`, "alpha")
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	id, _ := res.LastInsertId()
	if err := db1.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// Reopen: integers come back from JSON as float64 and WHERE must
	// still match the int64 query argument.
	db2, err := sql.Open("keyfile", path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer db2.Close()

	var label string
	if err := db2.QueryRow(`SELECT label FROM nums WHERE id = ?`, id).Scan(&label); err != nil {
		t.Fatalf("query after reopen: %v", err)
	}
	if label != "alpha" {
		t.Fatalf("label = %q", label)
	}

	if _, err := db2.Exec(`UPDATE nums SET label = ? WHERE id = ?`, "beta", id); err != nil {
		t.Fatalf("update after reopen: %v", err)
	}
	if err := db2.QueryRow(`SELECT label FROM nums WHERE id = ?`, id).Scan(&label); err != nil {
		t.Fatalf("query updated row: %v", err)
	}
	if label != "beta" {
		t.Fatalf("updated label = %q", label)
	}
}
