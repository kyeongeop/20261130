// Package filedrv is a small database/sql driver that persists tables in
// a local JSON file. It implements the standard driver interfaces on top
// of encoding/json, so the whole console stays a single standard-library
// process with no external database dependency.
//
// The supported SQL subset covers CREATE TABLE, INSERT, UPDATE, DELETE
// and SELECT with equality WHERE clauses and a single ORDER BY column.
package filedrv

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
)

// DriverName is the name used with sql.Open.
const DriverName = "keyfile"

func init() {
	sql.Register(DriverName, &Driver{})
}

// Driver implements driver.Driver.
type Driver struct{}

var (
	registryMu sync.Mutex
	registry   = map[string]*fileDB{}
)

// Open returns a connection to the shared file-backed database at dsn.
func (d *Driver) Open(dsn string) (driver.Conn, error) {
	path, err := filepath.Abs(dsn)
	if err != nil {
		return nil, err
	}

	registryMu.Lock()
	fdb, ok := registry[path]
	if !ok {
		fdb, err = openFileDB(path)
		if err != nil {
			registryMu.Unlock()
			return nil, err
		}
		registry[path] = fdb
	}
	registryMu.Unlock()

	return &conn{fdb: fdb}, nil
}

type tableSchema struct {
	Columns []string
	PK      string
	AutoInc bool
}

type snapshot struct {
	tables map[string]map[int64]map[string]any
	seq    map[string]int64
}

type fileDB struct {
	path   string
	mu     sync.RWMutex
	schema map[string]tableSchema
	tables map[string]map[int64]map[string]any
	seq    map[string]int64
}

type persisted struct {
	Schema map[string]tableSchema              `json:"schema"`
	Tables map[string]map[int64]map[string]any `json:"tables"`
	Seq    map[string]int64                    `json:"seq"`
}

func openFileDB(path string) (*fileDB, error) {
	fdb := &fileDB{
		path:   path,
		schema: map[string]tableSchema{},
		tables: map[string]map[int64]map[string]any{},
		seq:    map[string]int64{},
	}
	raw, err := os.ReadFile(path)
	switch {
	case err == nil:
		var p persisted
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		fdb.schema = p.Schema
		fdb.tables = p.Tables
		fdb.seq = p.Seq
	case os.IsNotExist(err):
	default:
		return nil, err
	}
	return fdb, nil
}

// flush writes the database atomically (temp file + rename).
func (f *fileDB) flushLocked() error {
	p := persisted{Schema: f.schema, Tables: f.tables, Seq: f.seq}
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	tmp := f.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, f.path)
}

func (f *fileDB) snapshotLocked() snapshot {
	tables := make(map[string]map[int64]map[string]any, len(f.tables))
	for t, rows := range f.tables {
		cp := make(map[int64]map[string]any, len(rows))
		for id, row := range rows {
			rowCp := make(map[string]any, len(row))
			for k, v := range row {
				rowCp[k] = v
			}
			cp[id] = rowCp
		}
		tables[t] = cp
	}
	seq := make(map[string]int64, len(f.seq))
	for k, v := range f.seq {
		seq[k] = v
	}
	return snapshot{tables: tables, seq: seq}
}

// Conn implements driver.Conn plus the context exec/query interfaces.
type conn struct {
	fdb *fileDB
	tx  *txState
}

type txState struct {
	snap   snapshot
	active bool
}

var (
	_ driver.Conn           = (*conn)(nil)
	_ driver.ExecerContext  = (*conn)(nil)
	_ driver.QueryerContext = (*conn)(nil)
)

func (c *conn) Prepare(query string) (driver.Stmt, error) {
	return &stmt{conn: c, query: query}, nil
}

func (c *conn) Close() error { return nil }

func (c *conn) Begin() (driver.Tx, error) {
	if c.tx != nil && c.tx.active {
		return nil, errors.New("filedrv: nested transactions are not supported")
	}
	c.fdb.mu.Lock()
	c.tx = &txState{snap: c.fdb.snapshotLocked(), active: true}
	return &tx{conn: c}, nil
}

// lockForExec serializes standalone statements; transactional statements
// already hold the write lock acquired in Begin.
func (c *conn) lockForExec() {
	if c.tx == nil || !c.tx.active {
		c.fdb.mu.Lock()
	}
}

func (c *conn) unlockForExec() {
	if c.tx == nil || !c.tx.active {
		c.fdb.mu.Unlock()
	}
}

func (c *conn) lockForQuery() {
	if c.tx == nil || !c.tx.active {
		c.fdb.mu.RLock()
	}
}

func (c *conn) unlockForQuery() {
	if c.tx == nil || !c.tx.active {
		c.fdb.mu.RUnlock()
	}
}

func (c *conn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	return c.exec(query, namedValues(args))
}

// flush persists immediately for standalone statements but waits for
// Commit while a transaction is active.
func (c *conn) flush() error {
	if c.tx != nil && c.tx.active {
		return nil
	}
	return c.fdb.flushLocked()
}

func (c *conn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	return c.query(query, namedValues(args))
}

func namedValues(args []driver.NamedValue) []driver.Value {
	out := make([]driver.Value, len(args))
	for i, arg := range args {
		out[i] = arg.Value
	}
	return out
}

// Stmt satisfies driver.Stmt; statements are executed directly on the conn.
type stmt struct {
	conn  *conn
	query string
}

func (s *stmt) Close() error  { return nil }
func (s *stmt) NumInput() int { return -1 }

func (s *stmt) Exec(args []driver.Value) (driver.Result, error) {
	return s.conn.exec(s.query, args)
}

func (s *stmt) Query(args []driver.Value) (driver.Rows, error) {
	return s.conn.query(s.query, args)
}

// Tx implements driver.Tx.
type tx struct {
	conn *conn
}

func (t *tx) Commit() error {
	c := t.conn
	if c.tx == nil || !c.tx.active {
		return errors.New("filedrv: commit without active transaction")
	}
	err := c.fdb.flushLocked()
	c.tx = nil
	c.fdb.mu.Unlock()
	return err
}

func (t *tx) Rollback() error {
	c := t.conn
	if c.tx == nil || !c.tx.active {
		return errors.New("filedrv: rollback without active transaction")
	}
	c.fdb.tables = c.tx.snap.tables
	c.fdb.seq = c.tx.snap.seq
	c.tx = nil
	c.fdb.mu.Unlock()
	return nil
}

// Rows implements driver.Rows.
type rows struct {
	columns []string
	items   []map[string]any
	idx     int
}

var _ driver.Rows = (*rows)(nil)

func (r *rows) Columns() []string { return r.columns }

func (r *rows) Close() error {
	r.items = nil
	return nil
}

func (r *rows) Next(dest []driver.Value) error {
	if r.idx >= len(r.items) {
		return io.EOF
	}
	row := r.items[r.idx]
	r.idx++
	for i, col := range r.columns {
		v, ok := row[col]
		if !ok {
			dest[i] = nil
			continue
		}
		dest[i] = v
	}
	return nil
}
