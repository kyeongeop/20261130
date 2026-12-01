// Package state persists rotation state behind database/sql using a small
// embedded driver backed by a JSON file, keeping the tool stdlib-only.
package state

import (
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
)

func init() {
	sql.Register("rotstate", &Driver{})
}

// Driver implements driver.Driver. The DSN is the path of the JSON file.
type Driver struct{}

// Open opens (or creates) the JSON-backed store.
func (d *Driver) Open(name string) (driver.Conn, error) {
	c := &conn{path: name}
	if err := c.load(); err != nil {
		return nil, err
	}
	return c, nil
}

type table struct {
	Columns []string         `json:"columns"`
	Rows    []map[string]any `json:"rows"`
}

type conn struct {
	mu     sync.Mutex
	path   string
	tables map[string]*table
}

func (c *conn) load() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tables = map[string]*table{}
	data, err := os.ReadFile(c.path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("state: read %s: %w", c.path, err)
	}
	if len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, &c.tables); err != nil {
		return fmt.Errorf("state: parse %s: %w", c.path, err)
	}
	return nil
}

func (c *conn) flushLocked() error {
	data, err := json.MarshalIndent(c.tables, "", "  ")
	if err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}

func (c *conn) Prepare(query string) (driver.Stmt, error) {
	return &stmt{conn: c, query: query}, nil
}

func (c *conn) Close() error { return nil }

func (c *conn) Begin() (driver.Tx, error) { return tx{}, nil }

// tx is a no-op transaction: every statement auto-commits. The store only
// issues single-statement logical operations, so this is sufficient.
type tx struct{}

func (tx) Commit() error   { return nil }
func (tx) Rollback() error { return nil }

type stmt struct {
	conn  *conn
	query string
}

func (s *stmt) Close() error { return nil }

func (s *stmt) NumInput() int { return strings.Count(s.query, "?") }

func (s *stmt) Exec(args []driver.Value) (driver.Result, error) {
	s.conn.mu.Lock()
	defer s.conn.mu.Unlock()
	n, err := s.execLocked(args)
	if err != nil {
		return nil, err
	}
	if err := s.conn.flushLocked(); err != nil {
		return nil, err
	}
	return result(n), nil
}

func (s *stmt) Query(args []driver.Value) (driver.Rows, error) {
	s.conn.mu.Lock()
	defer s.conn.mu.Unlock()
	return s.queryLocked(args)
}

type result int64

func (r result) LastInsertId() (int64, error) { return 0, nil }
func (r result) RowsAffected() (int64, error) { return int64(r), nil }

type rows struct {
	cols []string
	data [][]driver.Value
	pos  int
}

func (r *rows) Columns() []string { return r.cols }
func (r *rows) Close() error      { return nil }

func (r *rows) Next(dest []driver.Value) error {
	if r.pos >= len(r.data) {
		return io.EOF
	}
	copy(dest, r.data[r.pos])
	r.pos++
	return nil
}
