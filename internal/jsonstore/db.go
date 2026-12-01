// Package jsonstore is a small, dependency-free database/sql driver backed by
// a single JSON file. It exists so the key rotation console can use the
// standard database/sql API (and be tested in a clean directory) without any
// external modules or cgo.
//
// The supported SQL subset is intentionally narrow and matches exactly what
// the rotation console needs:
//
//	CREATE TABLE [IF NOT EXISTS] name (col TYPE, ...)
//	INSERT INTO name (cols) VALUES (?, ...)
//	UPDATE name SET col = ? [, ...] WHERE col = ? [AND ...]
//	DELETE FROM name WHERE col = ? [AND ...]
//	SELECT cols|* FROM name [WHERE ...] [ORDER BY col ASC|DESC] [LIMIT n]
//
// Only "?" positional parameters and "=" predicates joined by AND are
// supported. Transactions are serialised through a single mutex.
package jsonstore

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// table is an ordered column definition plus the stored rows.
type table struct {
	Columns []string
	Rows    []map[string]any
}

// DB is the shared backend behind every connection of a given file.
type DB struct {
	mu       sync.RWMutex
	path     string
	refs     int
	tables   map[string]*table
	seq      map[string]int64
	txActive bool
	snapshot map[string]*table
	seqSnap  map[string]int64
}

// deepCopyTables returns an independent copy of every table and row so a
// rollback can restore the exact pre-transaction state.
func deepCopyTables(src map[string]*table) map[string]*table {
	dst := make(map[string]*table, len(src))
	for name, t := range src {
		cp := &table{Columns: append([]string(nil), t.Columns...)}
		for _, row := range t.Rows {
			rowCopy := make(map[string]any, len(row))
			for k, v := range row {
				rowCopy[k] = v
			}
			cp.Rows = append(cp.Rows, rowCopy)
		}
		dst[name] = cp
	}
	return dst
}

func deepCopySeq(src map[string]int64) map[string]int64 {
	dst := make(map[string]int64, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

var (
	openMu sync.Mutex
	openDB = map[string]*DB{}
)

// open returns the shared DB for path, loading the JSON file on first use.
func open(path string) (*DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	openMu.Lock()
	defer openMu.Unlock()
	if db, ok := openDB[abs]; ok {
		db.refs++
		return db, nil
	}
	db := &DB{path: abs, tables: map[string]*table{}, seq: map[string]int64{}}
	if err := db.load(); err != nil {
		return nil, err
	}
	db.refs = 1
	openDB[abs] = db
	return db, nil
}

// release decrements the reference count, flushing and dropping the backend
// once the last connection closes.
func (db *DB) release() error {
	openMu.Lock()
	defer openMu.Unlock()
	db.refs--
	if db.refs > 0 {
		return nil
	}
	if err := db.persistLocked(); err != nil {
		return err
	}
	delete(openDB, db.path)
	return nil
}

type fileFormat struct {
	Seq    map[string]int64          `json:"seq"`
	Tables map[string]map[string]any `json:"tables"`
}

func (db *DB) load() error {
	data, err := os.ReadFile(db.path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	var f fileFormat
	if err := json.Unmarshal(data, &f); err != nil {
		return fmt.Errorf("jsonstore: corrupt data file: %w", err)
	}
	db.seq = f.Seq
	for name, raw := range f.Tables {
		cols, _ := raw["columns"].([]any)
		rows, _ := raw["rows"].([]any)
		t := &table{}
		for _, c := range cols {
			if s, ok := c.(string); ok {
				t.Columns = append(t.Columns, s)
			}
		}
		for _, r := range rows {
			if m, ok := r.(map[string]any); ok {
				t.Rows = append(t.Rows, m)
			}
		}
		db.tables[name] = t
	}
	return nil
}

// persist writes the whole database atomically (temp file + rename).
func (db *DB) persist() error {
	db.mu.RLock()
	defer db.mu.RUnlock()
	return db.persistLocked()
}

func (db *DB) persistLocked() error {
	f := fileFormat{Seq: db.seq, Tables: map[string]map[string]any{}}
	for name, t := range db.tables {
		f.Tables[name] = map[string]any{
			"columns": t.Columns,
			"rows":    t.Rows,
		}
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(db.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp := db.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, db.path)
}
