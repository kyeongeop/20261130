package jsonstore

import (
	"database/sql/driver"
	"io"
)

// stmt implements driver.Stmt by re-parsing on each execution. The SQL subset
// is small enough that statement caching would add complexity without value.
type stmt struct {
	conn  *conn
	query string
}

var (
	_ driver.Stmt = (*stmt)(nil)
	_ driver.Rows = (*rows)(nil)
)

func (s *stmt) Close() error { return nil }

func (s *stmt) NumInput() int {
	plan, err := parse(s.query)
	if err != nil {
		return -1
	}
	return plan.placeholders
}

func (s *stmt) Exec(args []driver.Value) (driver.Result, error) {
	plan, err := parse(s.query)
	if err != nil {
		return nil, err
	}
	values, err := positionalValues(args)
	if err != nil {
		return nil, err
	}
	return s.conn.backend.exec(plan, values, !s.conn.backend.txActive)
}

func (s *stmt) Query(args []driver.Value) (driver.Rows, error) {
	plan, err := parse(s.query)
	if err != nil {
		return nil, err
	}
	values, err := positionalValues(args)
	if err != nil {
		return nil, err
	}
	return s.conn.backend.query(plan, values, !s.conn.backend.txActive)
}

// rows implements driver.Rows over an in-memory snapshot.
type rows struct {
	columns []string
	data    [][]any
	index   int
}

func (r *rows) Columns() []string { return r.columns }

func (r *rows) Close() error {
	r.data = nil
	return nil
}

func (r *rows) Next(dest []driver.Value) error {
	if r.index >= len(r.data) {
		return io.EOF
	}
	row := r.data[r.index]
	r.index++
	for i := range dest {
		dest[i] = row[i]
	}
	return nil
}
