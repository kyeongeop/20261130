package filedb

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var (
	insertRe = regexp.MustCompile(`(?i)^INSERT\s+INTO\s+evidence\s*\(([^)]+)\)\s*VALUES\s*\(([^)]+)\)$`)
	selectRe = regexp.MustCompile(`(?i)^SELECT\s+(.+?)\s+FROM\s+evidence(?:\s+WHERE\s+(.+))?$`)
	deleteRe = regexp.MustCompile(`(?i)^DELETE\s+FROM\s+evidence(?:\s+WHERE\s+(.+))?$`)
	whereRe  = regexp.MustCompile(`(?i)^([a-z_]+)\s*(=|!=)\s*\?((?:\s+AND\s+.+)*)$`)
)

func parseQuery(query string) (*stmt, error) {
	q := strings.TrimSpace(query)
	q = strings.TrimSuffix(q, ";")

	if m := insertRe.FindStringSubmatch(q); m != nil {
		cols := splitCSV(m[1])
		if err := validateColumns(cols); err != nil {
			return nil, err
		}
		placeholders := splitCSV(m[2])
		for _, p := range placeholders {
			if strings.TrimSpace(p) != "?" {
				return nil, errors.New("filedb: only ? placeholders are supported")
			}
		}
		if len(placeholders) != len(cols) {
			return nil, errors.New("filedb: column/placeholder count mismatch")
		}
		return &stmt{kind: "insert", columns: cols, numInput: len(cols)}, nil
	}

	if m := deleteRe.FindStringSubmatch(q); m != nil {
		filters, n, err := parseWhere(m[1])
		if err != nil {
			return nil, err
		}
		return &stmt{kind: "delete", filters: filters, numInput: n}, nil
	}

	if m := selectRe.FindStringSubmatch(q); m != nil {
		selected := splitCSV(m[1])
		if len(selected) == 1 && strings.EqualFold(selected[0], "COUNT(*)") {
			filters, n, err := parseWhere(m[2])
			if err != nil {
				return nil, err
			}
			return &stmt{kind: "count", columns: []string{"count(*)"}, filters: filters, numInput: n}, nil
		}
		if err := validateColumns(selected); err != nil {
			return nil, err
		}
		filters, n, err := parseWhere(m[2])
		if err != nil {
			return nil, err
		}
		return &stmt{kind: "select", columns: selected, filters: filters, numInput: n}, nil
	}

	return nil, fmt.Errorf("filedb: unsupported query: %s", q)
}

func parseWhere(clause string) ([]filter, int, error) {
	clause = strings.TrimSpace(clause)
	if clause == "" {
		return nil, 0, nil
	}
	var filters []filter
	remaining := clause
	for remaining != "" {
		m := whereRe.FindStringSubmatch(remaining)
		if m == nil {
			return nil, 0, fmt.Errorf("filedb: unsupported WHERE clause: %s", remaining)
		}
		col := strings.ToLower(m[1])
		if !allowedColumn(col) {
			return nil, 0, fmt.Errorf("filedb: unknown column %q", col)
		}
		filters = append(filters, filter{column: col, op: m[2]})
		rest := strings.TrimSpace(m[3])
		remaining = strings.TrimPrefix(rest, "AND ")
		remaining = strings.TrimPrefix(remaining, "and ")
	}
	return filters, len(filters), nil
}

func splitCSV(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, strings.ToLower(strings.TrimSpace(p)))
	}
	return out
}

func validateColumns(cols []string) error {
	if len(cols) == 1 && cols[0] == "*" {
		return nil
	}
	for _, col := range cols {
		if !allowedColumn(col) {
			return fmt.Errorf("filedb: unknown column %q", col)
		}
	}
	return nil
}

func allowedColumn(col string) bool {
	for _, known := range Columns {
		if col == known {
			return true
		}
	}
	return false
}

func jsonUnmarshal(data []byte, v any) error {
	return json.Unmarshal(data, v)
}

func jsonMarshalIndent(v any) ([]byte, error) {
	return json.MarshalIndent(v, "", "  ")
}
