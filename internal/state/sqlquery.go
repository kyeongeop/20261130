package state

import (
	"database/sql/driver"
	"fmt"
	"strings"
)

func (s *stmt) queryLocked(args []driver.Value) (driver.Rows, error) {
	q := normalize(s.query)
	if !strings.HasPrefix(q, "SELECT ") {
		return nil, fmt.Errorf("state: unsupported query: %s", q)
	}
	name := between(q, " FROM ", "")
	whereID := ""
	if i := strings.Index(name, " WHERE id = ?"); i >= 0 {
		name = name[:i]
		if len(args) > 0 {
			whereID = fmt.Sprint(args[0])
		}
	}
	groupBy := ""
	if i := strings.Index(name, " GROUP BY "); i >= 0 {
		groupBy = strings.TrimSpace(name[i+len(" GROUP BY "):])
		name = name[:i]
	}
	t, ok := s.conn.tables[name]
	if !ok {
		return nil, fmt.Errorf("state: no such table %q", name)
	}
	cols := splitCSV(between(q, "SELECT ", " FROM "))
	var matched []map[string]any
	for _, row := range t.Rows {
		if whereID != "" && fmt.Sprint(row["id"]) != whereID {
			continue
		}
		matched = append(matched, row)
	}
	if groupBy != "" {
		return groupRows(cols, groupBy, matched), nil
	}
	r := &rows{cols: cols}
	for _, row := range matched {
		vals := make([]driver.Value, len(cols))
		for i, c := range cols {
			vals[i] = row[c]
		}
		r.data = append(r.data, vals)
	}
	return r, nil
}

func groupRows(cols []string, groupBy string, matched []map[string]any) *rows {
	counts := map[string]int64{}
	var order []string
	for _, row := range matched {
		key := fmt.Sprint(row[groupBy])
		if _, ok := counts[key]; !ok {
			order = append(order, key)
		}
		counts[key]++
	}
	r := &rows{cols: cols}
	for _, key := range order {
		vals := make([]driver.Value, len(cols))
		for i, c := range cols {
			if c == groupBy {
				vals[i] = key
			} else if strings.HasPrefix(c, "COUNT(") {
				vals[i] = counts[key]
			}
		}
		r.data = append(r.data, vals)
	}
	return r
}
