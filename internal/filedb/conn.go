package filedb

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
)

type conn struct {
	db *fileDB
}

func (c *conn) Prepare(query string) (driver.Stmt, error) {
	return c.prepare(query)
}

func (c *conn) PrepareContext(_ context.Context, query string) (driver.Stmt, error) {
	return c.prepare(query)
}

func (c *conn) prepare(query string) (driver.Stmt, error) {
	stmt, err := parseQuery(query)
	if err != nil {
		return nil, err
	}
	stmt.db = c.db
	return stmt, nil
}

func (c *conn) Close() error { return nil }

func (c *conn) Begin() (driver.Tx, error) {
	return &tx{db: c.db}, nil
}

type tx struct{ db *fileDB }

func (t *tx) Commit() error   { return t.db.persist() }
func (t *tx) Rollback() error { return t.db.load() }

type stmt struct {
	db       *fileDB
	kind     string // insert, select, count, delete
	columns  []string
	filters  []filter
	numInput int
}

type filter struct {
	column string
	op     string
}

func (s *stmt) Close() error  { return nil }
func (s *stmt) NumInput() int { return s.numInput }

func (s *stmt) Exec(args []driver.Value) (driver.Result, error) {
	values, err := toStrings(args)
	if err != nil {
		return nil, err
	}
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	switch s.kind {
	case "insert":
		if len(values) != len(s.columns) {
			return nil, fmt.Errorf("filedb: expected %d args, got %d", len(s.columns), len(values))
		}
		record := row{}
		for i, col := range s.columns {
			record[col] = values[i]
		}
		s.db.rows = append(s.db.rows, record)
		return driver.RowsAffected(1), s.db.persist()
	case "delete":
		if err := s.checkArgs(values); err != nil {
			return nil, err
		}
		kept := s.db.rows[:0]
		deleted := 0
		for _, r := range s.db.rows {
			if s.matches(r, values) {
				deleted++
				continue
			}
			kept = append(kept, r)
		}
		s.db.rows = kept
		return driver.RowsAffected(deleted), s.db.persist()
	default:
		return nil, errors.New("filedb: statement does not support Exec")
	}
}

func (s *stmt) Query(args []driver.Value) (driver.Rows, error) {
	values, err := toStrings(args)
	if err != nil {
		return nil, err
	}
	if err := s.checkArgs(values); err != nil {
		return nil, err
	}
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	var out []row
	for _, r := range s.db.rows {
		if s.matches(r, values) {
			out = append(out, r)
		}
	}
	if s.kind == "count" {
		out = []row{{"count(*)": fmt.Sprintf("%d", len(out))}}
	}
	return &rows{columns: resultColumns(s.columns), data: out}, nil
}

func (s *stmt) checkArgs(values []string) error {
	if len(values) != len(s.filters) {
		return fmt.Errorf("filedb: expected %d args, got %d", len(s.filters), len(values))
	}
	return nil
}

func (s *stmt) matches(r row, values []string) bool {
	for i, f := range s.filters {
		got, ok := r[f.column]
		if !ok {
			return false
		}
		if f.op == "!=" {
			if got == values[i] {
				return false
			}
			continue
		}
		if got != values[i] {
			return false
		}
	}
	return true
}

func resultColumns(selected []string) []string {
	if len(selected) == 1 && selected[0] == "*" {
		return append([]string(nil), Columns...)
	}
	return selected
}

type rows struct {
	columns []string
	data    []row
	index   int
}

func (r *rows) Columns() []string { return append([]string(nil), r.columns...) }

func (r *rows) Close() error { return nil }

func (r *rows) Next(dest []driver.Value) error {
	if r.index >= len(r.data) {
		return errEof
	}
	current := r.data[r.index]
	r.index++
	for i, col := range r.columns {
		dest[i] = current[col]
	}
	return nil
}

func toStrings(args []driver.Value) ([]string, error) {
	out := make([]string, len(args))
	for i, arg := range args {
		switch v := arg.(type) {
		case nil:
			out[i] = ""
		case string:
			out[i] = v
		case []byte:
			out[i] = string(v)
		case int64:
			out[i] = fmt.Sprintf("%d", v)
		case float64:
			out[i] = fmt.Sprintf("%v", v)
		case bool:
			out[i] = fmt.Sprintf("%t", v)
		default:
			return nil, fmt.Errorf("filedb: unsupported arg type %T", arg)
		}
	}
	return out, nil
}

var errEof = io.EOF
