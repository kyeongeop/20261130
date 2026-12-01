package jsonstore_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"keyrotation/internal/jsonstore"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.json")
	db, err := sql.Open(jsonstore.DriverName, path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestCRUDAndPersistence(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `CREATE TABLE widgets (
		id INTEGER PRIMARY KEY, name VARCHAR(64) NOT NULL, count INTEGER)`); err != nil {
		t.Fatalf("create: %v", err)
	}
	// Idempotent second creation with IF NOT EXISTS.
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS widgets (id INTEGER)`); err != nil {
		t.Fatalf("create if not exists: %v", err)
	}
	res, err := db.ExecContext(ctx, `INSERT INTO widgets (id, name, count) VALUES (?, ?, ?)`, 1, "alpha", 7)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	if id, _ := res.LastInsertId(); id != 1 {
		t.Fatalf("last insert id = %d, want 1", id)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO widgets (id, name, count) VALUES (?, ?, ?)`, 2, "beta", 3); err != nil {
		t.Fatalf("insert 2: %v", err)
	}

	rows, err := db.QueryContext(ctx, `SELECT id, name, count FROM widgets ORDER BY id ASC`)
	if err != nil {
		t.Fatalf("select: %v", err)
	}
	type widget struct {
		id    int64
		name  string
		count int64
	}
	var got []widget
	for rows.Next() {
		var w widget
		if err := rows.Scan(&w.id, &w.name, &w.count); err != nil {
			t.Fatalf("scan: %v", err)
		}
		got = append(got, w)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].name != "alpha" || got[1].count != 3 {
		t.Fatalf("unexpected rows: %+v", got)
	}

	upd, err := db.ExecContext(ctx, `UPDATE widgets SET name = ? WHERE id = ?`, "alpha-2", 1)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if n, _ := upd.RowsAffected(); n != 1 {
		t.Fatalf("rows affected = %d, want 1", n)
	}
	var name string
	if err := db.QueryRowContext(ctx, `SELECT name FROM widgets WHERE id = ?`, 1).Scan(&name); err != nil {
		t.Fatalf("query row: %v", err)
	}
	if name != "alpha-2" {
		t.Fatalf("name = %q, want alpha-2", name)
	}

	del, err := db.ExecContext(ctx, `DELETE FROM widgets WHERE id = ?`, 2)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if n, _ := del.RowsAffected(); n != 1 {
		t.Fatalf("deleted rows = %d, want 1", n)
	}
	remaining, err := db.QueryContext(ctx, `SELECT * FROM widgets`)
	if err != nil {
		t.Fatalf("select star: %v", err)
	}
	n := 0
	for remaining.Next() {
		n++
	}
	remaining.Close()
	if n != 1 {
		t.Fatalf("remaining rows = %d, want 1", n)
	}

	// QueryRow on a missing row must surface sql.ErrNoRows.
	err = db.QueryRowContext(ctx, `SELECT name FROM widgets WHERE id = ?`, 99).Scan(&name)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("want sql.ErrNoRows, got %v", err)
	}
}

func TestUpdateMultipleSetColumnsAndWhere(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `CREATE TABLE tasks (
		id INTEGER PRIMARY KEY, owner VARCHAR(32), done VARCHAR(8), closed_at VARCHAR(40))`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO tasks (owner, done, closed_at) VALUES (?, ?, ?)`, "ops", "false", nil); err != nil {
		t.Fatal(err)
	}
	res, err := db.ExecContext(ctx,
		`UPDATE tasks SET done = ?, closed_at = ? WHERE id = ?`, "true", "2026-12-01T00:00:00Z", 1)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		t.Fatalf("rows affected = %d, want 1", n)
	}
	var done, closedAt string
	var id int64
	if err := db.QueryRowContext(ctx, `SELECT id, done, closed_at FROM tasks WHERE owner = ?`, "ops").
		Scan(&id, &done, &closedAt); err != nil {
		t.Fatal(err)
	}
	if done != "true" || closedAt != "2026-12-01T00:00:00Z" || id != 1 {
		t.Fatalf("unexpected row: id=%d done=%s closed=%s", id, done, closedAt)
	}

	// A WHERE predicate that matches nothing must report zero rows and leave
	// the data untouched.
	res, err = db.ExecContext(ctx, `UPDATE tasks SET done = ? WHERE id = ?`, "maybe", 99)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := res.RowsAffected(); n != 0 {
		t.Fatalf("rows affected = %d, want 0", n)
	}
}

func TestTransactionCommitAndRollback(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `CREATE TABLE items (id INTEGER, tag VARCHAR(16))`); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO items (id, tag) VALUES (?, ?)`, 1, "tentative"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	err = db.QueryRowContext(ctx, `SELECT tag FROM items WHERE id = ?`, 1).Scan(new(string))
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("rolled-back row visible, err=%v", err)
	}

	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO items (id, tag) VALUES (?, ?)`, 2, "committed"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var tag string
	if err := db.QueryRowContext(ctx, `SELECT tag FROM items WHERE id = ?`, 2).Scan(&tag); err != nil {
		t.Fatalf("committed row missing: %v", err)
	}
	if tag != "committed" {
		t.Fatalf("tag = %q", tag)
	}
}

func TestReopenLoadsPersistedData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reopen.json")
	db, err := sql.Open(jsonstore.DriverName, path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `CREATE TABLE kv (k VARCHAR(8), v INTEGER)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO kv (k, v) VALUES (?, ?)`, "x", 42); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db2, err := sql.Open(jsonstore.DriverName, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	db2.SetMaxOpenConns(1)
	var v int64
	if err := db2.QueryRowContext(ctx, `SELECT v FROM kv WHERE k = ?`, "x").Scan(&v); err != nil {
		t.Fatalf("reopen query: %v", err)
	}
	if v != 42 {
		t.Fatalf("v = %d, want 42", v)
	}
	// Numbers come back as float64 after the JSON round trip, so a numeric
	// WHERE predicate and an UPDATE must still match the persisted row.
	res, err := db2.ExecContext(ctx, `UPDATE kv SET v = ? WHERE k = ?`, 7, "x")
	if err != nil {
		t.Fatalf("reopen update: %v", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		t.Fatalf("reopen update affected %d rows, want 1", n)
	}
	if err := db2.QueryRowContext(ctx, `SELECT v FROM kv WHERE k = ?`, "x").Scan(&v); err != nil {
		t.Fatalf("reopen re-query: %v", err)
	}
	if v != 7 {
		t.Fatalf("v = %d after update, want 7", v)
	}
}

func TestMalformedSQLRejected(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `DROP TABLE anything`); err == nil {
		t.Fatal("expected unsupported statement to fail")
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE t (id INTEGER`); err == nil {
		t.Fatal("expected unbalanced create to fail")
	}
	if err := db.QueryRowContext(ctx, `SELECT id FROM t WHERE id = ?`, 1).Scan(new(int)); err == nil {
		t.Fatal("expected unknown table error")
	}
}

func TestIntParameterMatchesAutoIncrementColumn(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `CREATE TABLE jobs (id INTEGER PRIMARY KEY, state VARCHAR(8))`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO jobs (state) VALUES (?)`, "queued"); err != nil {
		t.Fatal(err)
	}
	// The application passes a plain int (not int64) while the stored
	// auto-increment value is int64; the predicate must still match.
	res, err := db.ExecContext(ctx, `UPDATE jobs SET state = ? WHERE id = ?`, "done", 1)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		t.Fatalf("rows affected = %d, want 1", n)
	}
	var state string
	if err := db.QueryRowContext(ctx, `SELECT state FROM jobs WHERE id = ?`, 1).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "done" {
		t.Fatalf("state = %q, want done", state)
	}
}
