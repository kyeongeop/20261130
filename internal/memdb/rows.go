package memdb

import (
	"database/sql/driver"
	"io"
)

type memRows struct {
	columns []string
	rows    []row
	cursor  int
}

func (r *memRows) Columns() []string {
	out := make([]string, len(r.columns))
	copy(out, r.columns)
	return out
}

func (r *memRows) Close() error { return nil }

func (r *memRows) Next(dest []driver.Value) error {
	if r.cursor >= len(r.rows) {
		return io.EOF
	}
	current := r.rows[r.cursor]
	for i, col := range r.columns {
		dest[i] = current[col]
	}
	r.cursor++
	return nil
}

type execResult struct {
	affected int64
}

func result(affected int64) driver.Result {
	return execResult{affected: affected}
}

func (r execResult) LastInsertId() (int64, error) {
	return 0, nil
}

func (r execResult) RowsAffected() (int64, error) {
	return r.affected, nil
}
