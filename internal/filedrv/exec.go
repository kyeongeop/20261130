package filedrv

import (
	"database/sql/driver"
	"errors"
	"sort"
)

func (c *conn) exec(query string, args []driver.Value) (driver.Result, error) {
	tokens := tokenize(query)
	if len(tokens) == 0 {
		return nil, errSQL("empty statement")
	}
	switch tokens[0] {
	case "create":
		return c.execCreate(tokens)
	case "insert":
		return c.execInsert(tokens, args)
	case "update":
		return c.execUpdate(tokens, args)
	case "delete":
		return c.execDelete(tokens, args)
	default:
		return nil, errSQL("unsupported statement: " + tokens[0])
	}
}

func (c *conn) query(query string, args []driver.Value) (driver.Rows, error) {
	tokens := tokenize(query)
	if len(tokens) == 0 || tokens[0] != "select" {
		return nil, errSQL("only SELECT is supported for Query")
	}
	stmt, err := parseSelect(tokens)
	if err != nil {
		return nil, err
	}

	c.lockForQuery()
	defer c.unlockForQuery()

	schema, ok := c.fdb.schema[stmt.table]
	if !ok {
		return nil, errSQL("unknown table: " + stmt.table)
	}
	columns := stmt.columns
	if len(columns) == 1 && columns[0] == "*" {
		columns = schema.Columns
	}

	var matched []map[string]any
	for _, row := range c.fdb.tables[stmt.table] {
		if matchesWhere(row, stmt.where, args) {
			matched = append(matched, row)
		}
	}
	sortRows(matched, stmt.orderCol, stmt.orderDesc, schema.PK)

	items := make([]map[string]any, 0, len(matched))
	for _, row := range matched {
		items = append(items, row)
	}
	return &rows{columns: columns, items: items}, nil
}

func (c *conn) execCreate(tokens []string) (driver.Result, error) {
	stmt, err := parseCreate(tokens)
	if err != nil {
		return nil, err
	}
	c.lockForExec()
	defer c.unlockForExec()
	if _, exists := c.fdb.schema[stmt.table]; exists {
		return driver.ResultNoRows, nil
	}
	c.fdb.schema[stmt.table] = tableSchema{
		Columns: stmt.columns,
		PK:      stmt.pk,
		AutoInc: stmt.autoInc,
	}
	c.fdb.tables[stmt.table] = map[int64]map[string]any{}
	if err := c.flush(); err != nil {
		return nil, err
	}
	return driver.ResultNoRows, nil
}

func (c *conn) execInsert(tokens []string, args []driver.Value) (driver.Result, error) {
	stmt, err := parseInsert(tokens)
	if err != nil {
		return nil, err
	}
	c.lockForExec()
	defer c.unlockForExec()

	schema, ok := c.fdb.schema[stmt.table]
	if !ok {
		return nil, errSQL("unknown table: " + stmt.table)
	}
	row := map[string]any{}
	var id int64
	for idx, col := range stmt.columns {
		valIdx := stmt.values[idx]
		var value any
		if valIdx >= 0 {
			if valIdx >= len(args) {
				return nil, errSQL("not enough parameters")
			}
			value = normalize(args[valIdx])
		}
		if col == schema.PK && schema.AutoInc {
			if n, isInt := value.(int64); isInt && n > id {
				id = n
			}
		}
		row[col] = value
	}
	if schema.AutoInc {
		c.fdb.seq[stmt.table]++
		id = c.fdb.seq[stmt.table]
		row[schema.PK] = id
	} else {
		id, _ = row[schema.PK].(int64)
	}
	if c.fdb.tables[stmt.table] == nil {
		c.fdb.tables[stmt.table] = map[int64]map[string]any{}
	}
	c.fdb.tables[stmt.table][id] = row
	if err := c.flush(); err != nil {
		return nil, err
	}
	return result{affected: 1, lastID: id}, nil
}

// result wraps RowsAffected with an explicit last-insert ID.
type result struct {
	affected int64
	lastID   int64
}

func (r result) LastInsertId() (int64, error) { return r.lastID, nil }
func (r result) RowsAffected() (int64, error) { return r.affected, nil }

func (c *conn) execUpdate(tokens []string, args []driver.Value) (driver.Result, error) {
	stmt, err := parseUpdate(tokens)
	if err != nil {
		return nil, err
	}
	c.lockForExec()
	defer c.unlockForExec()

	schema, ok := c.fdb.schema[stmt.table]
	if !ok {
		return nil, errSQL("unknown table: " + stmt.table)
	}
	var affected int64
	for id, row := range c.fdb.tables[stmt.table] {
		if !matchesWhere(row, stmt.where, args) {
			continue
		}
		for _, set := range stmt.set {
			if set.arg >= len(args) {
				return nil, errSQL("not enough parameters")
			}
			row[set.column] = normalize(args[set.arg])
		}
		c.fdb.tables[stmt.table][id] = row
		affected++
	}
	if err := c.flush(); err != nil {
		return nil, err
	}
	_ = schema
	return result{affected: affected, lastID: 0}, nil
}

func (c *conn) execDelete(tokens []string, args []driver.Value) (driver.Result, error) {
	where, _, err := parseDelete(tokens)
	if err != nil {
		return nil, err
	}
	table := tokens[2]
	c.lockForExec()
	defer c.unlockForExec()

	if _, ok := c.fdb.schema[table]; !ok {
		return nil, errSQL("unknown table: " + table)
	}
	var affected int64
	for id, row := range c.fdb.tables[table] {
		if matchesWhere(row, where, args) {
			delete(c.fdb.tables[table], id)
			affected++
		}
	}
	if err := c.flush(); err != nil {
		return nil, err
	}
	return result{affected: affected}, nil
}

func matchesWhere(row map[string]any, clauses []whereClause, args []driver.Value) bool {
	for _, clause := range clauses {
		if clause.arg >= len(args) {
			return false
		}
		got, exists := row[clause.column]
		if !exists {
			return false
		}
		if !equalValue(got, normalize(args[clause.arg])) {
			return false
		}
	}
	return true
}

func equalValue(a, b any) bool {
	// JSON round-trips integers as float64; treat numeric values as
	// equal when their numeric value matches regardless of width.
	if an, aok := numeric(a); aok {
		if bn, bok := numeric(b); bok {
			return an == bn
		}
	}
	return valueKey(a) == valueKey(b)
}

func numeric(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case float64:
		return n, true
	default:
		return 0, false
	}
}

func valueKey(v any) string {
	switch t := v.(type) {
	case nil:
		return "<nil>"
	case string:
		return "s:" + t
	case int64:
		return "i:" + itoa(t)
	case float64:
		return "f:" + ftoa(t)
	case bool:
		if t {
			return "b:1"
		}
		return "b:0"
	default:
		return "x:" + stringValue(t)
	}
}

func normalize(v driver.Value) any {
	switch t := v.(type) {
	case int:
		return int64(t)
	case int32:
		return int64(t)
	case []byte:
		return string(t)
	default:
		return v
	}
}

func sortRows(rows []map[string]any, col string, desc bool, pk string) {
	if col == "" {
		col = pk
	}
	sort.SliceStable(rows, func(i, j int) bool {
		less := compareValue(rows[i][col], rows[j][col]) < 0
		if desc {
			return !less
		}
		return less
	})
}

func compareValue(a, b any) int {
	if an, aok := numeric(a); aok {
		if bn, bok := numeric(b); bok {
			switch {
			case an < bn:
				return -1
			case an > bn:
				return 1
			default:
				return 0
			}
		}
	}
	ka, kb := valueKey(a), valueKey(b)
	switch {
	case ka < kb:
		return -1
	case ka > kb:
		return 1
	default:
		return 0
	}
}

var errUnsupported = errors.New("filedrv: unsupported value type")
