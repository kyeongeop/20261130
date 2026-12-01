package jsonstore

import (
	"database/sql/driver"
	"fmt"
	"reflect"
	"sort"
	"time"
)

// result implements driver.Result.
type result struct {
	lastID int64
	rows   int64
}

func (r result) LastInsertId() (int64, error) { return r.lastID, nil }
func (r result) RowsAffected() (int64, error) { return r.rows, nil }

// exec runs a write plan. When lock is true the call is not part of a
// transaction and must take the backend lock and persist on success itself.
func (db *DB) exec(pl *plan, args []any, lock bool) (driver.Result, error) {
	if len(args) != pl.placeholders {
		return nil, errArgCount
	}
	if lock {
		db.mu.Lock()
		defer db.mu.Unlock()
	}
	var (
		res result
		err error
	)
	switch pl.kind {
	case pkCreate:
		err = db.execCreate(pl)
	case pkInsert:
		res, err = db.execInsert(pl, args)
	case pkUpdate:
		res, err = db.execUpdate(pl, args)
	case pkDelete:
		res, err = db.execDelete(pl, args)
	default:
		err = errSyntax
	}
	if err != nil {
		return nil, err
	}
	if lock {
		if err := db.persistLocked(); err != nil {
			return nil, err
		}
	}
	return res, nil
}

func (db *DB) execCreate(pl *plan) error {
	if _, ok := db.tables[pl.table]; ok {
		if pl.ifNotExists {
			return nil
		}
		return fmt.Errorf("jsonstore: table %q already exists", pl.table)
	}
	db.tables[pl.table] = &table{Columns: append([]string(nil), pl.columns...)}
	return nil
}

func (db *DB) execInsert(pl *plan, args []any) (result, error) {
	t, ok := db.tables[pl.table]
	if !ok {
		return result{}, errNoTable
	}
	row := map[string]any{}
	for i, col := range pl.columns {
		if !t.hasColumn(col) {
			return result{}, errNoColumn
		}
		row[col] = normalize(args[i])
	}
	// Populate any missing column from the table's auto-increment sequence.
	var autoColumn string
	if len(row) < len(t.Columns) {
		provided := map[string]bool{}
		for _, col := range pl.columns {
			provided[col] = true
		}
		for _, col := range t.Columns {
			if provided[col] {
				continue
			}
			if autoColumn == "" {
				autoColumn = col
			}
			db.seq[pl.table+"#"+col]++
			row[col] = db.seq[pl.table+"#"+col]
		}
	}
	db.seq[pl.table]++
	rowID := db.seq[pl.table]
	if autoColumn != "" {
		if id, ok := row[autoColumn].(int64); ok {
			rowID = id
		}
	}
	t.Rows = append(t.Rows, row)
	return result{lastID: rowID, rows: 1}, nil
}

func (db *DB) execUpdate(pl *plan, args []any) (result, error) {
	t, ok := db.tables[pl.table]
	if !ok {
		return result{}, errNoTable
	}
	matched, err := db.matchRows(t, pl, args)
	if err != nil {
		return result{}, err
	}
	for _, idx := range matched {
		for i, col := range pl.setColumns {
			if !t.hasColumn(col) {
				return result{}, errNoColumn
			}
			t.Rows[idx][col] = normalize(args[i])
		}
	}
	return result{rows: int64(len(matched))}, nil
}

func (db *DB) execDelete(pl *plan, args []any) (result, error) {
	t, ok := db.tables[pl.table]
	if !ok {
		return result{}, errNoTable
	}
	matched, err := db.matchRows(t, pl, args)
	if err != nil {
		return result{}, err
	}
	for i := len(matched) - 1; i >= 0; i-- {
		idx := matched[i]
		t.Rows = append(t.Rows[:idx], t.Rows[idx+1:]...)
	}
	return result{rows: int64(len(matched))}, nil
}

// query runs a read plan, returning rows as a driver.Rows snapshot.
func (db *DB) query(pl *plan, args []any, lock bool) (driver.Rows, error) {
	if len(args) != pl.placeholders {
		return nil, errArgCount
	}
	if pl.kind != pkSelect {
		return nil, errSyntax
	}
	if lock {
		db.mu.RLock()
		defer db.mu.RUnlock()
	}
	t, ok := db.tables[pl.table]
	if !ok {
		return nil, errNoTable
	}
	matched, err := db.matchRows(t, pl, args)
	if err != nil {
		return nil, err
	}
	if pl.order != nil {
		if !t.hasColumn(pl.order.column) {
			return nil, errNoColumn
		}
		sort.SliceStable(matched, func(i, j int) bool {
			cmp := compareValues(t.Rows[matched[i]][pl.order.column], t.Rows[matched[j]][pl.order.column])
			if pl.order.desc {
				return cmp > 0
			}
			return cmp < 0
		})
	}
	if pl.limit >= 0 && len(matched) > pl.limit {
		matched = matched[:pl.limit]
	}
	columns := pl.columns
	if pl.star {
		columns = append([]string(nil), t.Columns...)
	}
	for _, col := range columns {
		if !t.hasColumn(col) {
			return nil, errNoColumn
		}
	}
	out := &rows{columns: columns}
	for _, idx := range matched {
		record := make([]any, len(columns))
		for i, col := range columns {
			record[i] = denormalize(t.Rows[idx][col])
		}
		out.data = append(out.data, record)
	}
	return out, nil
}

func (t *table) hasColumn(name string) bool {
	for _, col := range t.Columns {
		if col == name {
			return true
		}
	}
	return false
}

// matchRows returns the indexes of rows satisfying every WHERE predicate.
func (db *DB) matchRows(t *table, pl *plan, args []any) ([]int, error) {
	for _, pred := range pl.where {
		if !t.hasColumn(pred.column) {
			return nil, errNoColumn
		}
	}
	var matched []int
	for idx, row := range t.Rows {
		ok := true
		for _, pred := range pl.where {
			if !valuesEqual(normalize(row[pred.column]), normalize(args[pred.paramIndex])) {
				ok = false
				break
			}
		}
		if ok {
			matched = append(matched, idx)
		}
	}
	return matched, nil
}

// valuesEqual compares stored values across the JSON round trip: integers
// written as int64 come back as float64 after a file reload, so numeric
// comparisons must not depend on the concrete Go type.
func valuesEqual(a, b any) bool {
	if an, aok := numericValue(a); aok {
		bn, bok := numericValue(b)
		return bok && an == bn
	}
	return reflect.DeepEqual(a, b)
}

func numericValue(v any) (float64, bool) {
	switch x := v.(type) {
	case int:
		return float64(x), true
	case int8:
		return float64(x), true
	case int16:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint:
		return float64(x), true
	case uint8:
		return float64(x), true
	case uint16:
		return float64(x), true
	case uint32:
		return float64(x), true
	case uint64:
		return float64(x), true
	case float32:
		return float64(x), true
	case float64:
		return x, true
	default:
		return 0, false
	}
}

// normalize converts application values into JSON-friendly stored values.
func normalize(v any) any {
	switch x := v.(type) {
	case nil:
		return nil
	case time.Time:
		return x.UTC().Format(time.RFC3339Nano)
	case []byte:
		return string(x)
	case int:
		return int64(x)
	case int8:
		return int64(x)
	case int16:
		return int64(x)
	case int32:
		return int64(x)
	case int64:
		return x
	case uint:
		return int64(x)
	case uint8:
		return int64(x)
	case uint16:
		return int64(x)
	case uint32:
		return int64(x)
	case uint64:
		return int64(x)
	case float32:
		return float64(x)
	case float64:
		return x
	default:
		return v
	}
}

// denormalize is the read-side counterpart; the JSON file only carries the
// basic types below.
func denormalize(v any) any {
	switch x := v.(type) {
	case nil, string, bool, int64, float64:
		return x
	default:
		return v
	}
}

func compareValues(a, b any) int {
	switch av := a.(type) {
	case string:
		bv, ok := b.(string)
		if !ok {
			return 0
		}
		if av < bv {
			return -1
		}
		if av > bv {
			return 1
		}
		return 0
	case float64:
		bv, ok := b.(float64)
		if !ok {
			return 0
		}
		switch {
		case av < bv:
			return -1
		case av > bv:
			return 1
		default:
			return 0
		}
	case int64:
		bv, ok := b.(int64)
		if !ok {
			return 0
		}
		switch {
		case av < bv:
			return -1
		case av > bv:
			return 1
		default:
			return 0
		}
	default:
		return 0
	}
}
