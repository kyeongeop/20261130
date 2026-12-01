package state

import (
	"database/sql/driver"
	"fmt"
	"strings"
)

// This file evaluates the small, fixed set of SQL shapes the store issues:
//
//	CREATE TABLE IF NOT EXISTS <t> (...)
//	INSERT INTO <t> (c1, ...) VALUES (?, ...)
//	UPDATE <t> SET c1 = ?, ... WHERE id = ?
//	SELECT <cols> FROM <t> [WHERE id = ?] [GROUP BY <col>]

func normalize(query string) string {
	return strings.Join(strings.Fields(query), " ")
}

func splitCSV(s string) []string {
	parts := strings.Split(s, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func between(s, start, end string) string {
	i := strings.Index(s, start)
	if i < 0 {
		return ""
	}
	s = s[i+len(start):]
	if end == "" {
		return s
	}
	j := strings.Index(s, end)
	if j < 0 {
		return s
	}
	return s[:j]
}

func (s *stmt) execLocked(args []driver.Value) (int64, error) {
	q := normalize(s.query)
	switch {
	case strings.HasPrefix(q, "CREATE TABLE"):
		name := between(q, "EXISTS ", " (")
		if _, ok := s.conn.tables[name]; !ok {
			s.conn.tables[name] = &table{}
		}
		return 0, nil
	case strings.HasPrefix(q, "INSERT INTO"):
		return s.execInsert(q, args)
	case strings.HasPrefix(q, "UPDATE"):
		return s.execUpdate(q, args)
	}
	return 0, fmt.Errorf("state: unsupported statement: %s", q)
}

func (s *stmt) execInsert(q string, args []driver.Value) (int64, error) {
	name := between(q, "INSERT INTO ", " (")
	cols := splitCSV(between(q, "(", ") VALUES"))
	t, ok := s.conn.tables[name]
	if !ok {
		return 0, fmt.Errorf("state: no such table %q", name)
	}
	if len(cols) != len(args) {
		return 0, fmt.Errorf("state: insert into %s: %d columns, %d values", name, len(cols), len(args))
	}
	row := make(map[string]any, len(cols))
	for i, c := range cols {
		row[c] = args[i]
	}
	t.Columns = cols
	t.Rows = append(t.Rows, row)
	return 1, nil
}

func (s *stmt) execUpdate(q string, args []driver.Value) (int64, error) {
	name := between(q, "UPDATE ", " SET ")
	t, ok := s.conn.tables[name]
	if !ok {
		return 0, fmt.Errorf("state: no such table %q", name)
	}
	setPart := q
	if i := strings.Index(q, " WHERE id = ?"); i >= 0 {
		setPart = q[:i]
	}
	setPart = strings.TrimPrefix(setPart, "UPDATE "+name+" SET ")
	setCols := splitCSV(setPart)
	if len(setCols) != len(args)-1 {
		return 0, fmt.Errorf("state: update %s: %d set columns, %d values", name, len(setCols), len(args)-1)
	}
	id := fmt.Sprint(args[len(args)-1])
	var n int64
	for _, row := range t.Rows {
		if fmt.Sprint(row["id"]) != id {
			continue
		}
		for i, assignment := range setCols {
			col := strings.TrimSuffix(assignment, " = ?")
			row[col] = args[i]
		}
		n++
	}
	return n, nil
}
