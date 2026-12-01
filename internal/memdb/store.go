package memdb

import (
	"database/sql/driver"
	"errors"
	"strings"
	"sync"
)

// Columns describes the key_inventory table in column order.
var Columns = []string{
	"id", "service", "key_id", "purpose", "algorithm", "version",
	"owner", "environment", "fingerprint", "last_accessed", "updated_at",
}

type row map[string]driver.Value

type store struct {
	mu      sync.RWMutex
	created bool
	rows    map[string]row
	order   []string
}

func newStore() *store {
	return &store{rows: map[string]row{}}
}

func normalize(query string) string {
	query = strings.TrimSpace(query)
	query = strings.TrimSuffix(query, ";")
	return strings.Join(strings.Fields(query), " ")
}

func (s *store) exec(query string, args []driver.Value) (driver.Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	upper := strings.ToUpper(query)
	switch {
	case strings.HasPrefix(upper, "CREATE TABLE"):
		s.created = true
		return driver.ResultNoRows, nil
	case strings.HasPrefix(upper, "INSERT OR REPLACE INTO KEY_INVENTORY"):
		return s.execUpsert(args)
	case strings.HasPrefix(upper, "UPDATE KEY_INVENTORY SET LAST_ACCESSED"):
		return s.execTouch(args)
	case strings.HasPrefix(upper, "DELETE FROM KEY_INVENTORY"):
		return s.execDelete(args)
	default:
		return nil, errors.New("memdb: unsupported statement: " + query)
	}
}

func (s *store) execUpsert(args []driver.Value) (driver.Result, error) {
	if len(args) != len(Columns) {
		return nil, errors.New("memdb: upsert expects 11 bound values")
	}
	entry := row{}
	for i, col := range Columns {
		entry[col] = args[i]
	}
	id, _ := entry["id"].(string)
	if _, ok := s.rows[id]; !ok {
		s.order = append(s.order, id)
	}
	s.rows[id] = entry
	return result(1), nil
}

func (s *store) execTouch(args []driver.Value) (driver.Result, error) {
	if len(args) != 2 {
		return nil, errors.New("memdb: touch expects 2 bound values")
	}
	id, _ := args[1].(string)
	entry, ok := s.rows[id]
	if !ok {
		return result(0), nil
	}
	entry["last_accessed"] = args[0]
	s.rows[id] = entry
	return result(1), nil
}

func (s *store) execDelete(args []driver.Value) (driver.Result, error) {
	if len(args) != 1 {
		return nil, errors.New("memdb: delete expects 1 bound value")
	}
	id, _ := args[0].(string)
	if _, ok := s.rows[id]; !ok {
		return result(0), nil
	}
	delete(s.rows, id)
	for i, candidate := range s.order {
		if candidate == id {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}
	return result(1), nil
}

func (s *store) query(query string, args []driver.Value) (driver.Rows, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	upper := strings.ToUpper(query)
	switch {
	case !strings.HasPrefix(upper, "SELECT"):
		return nil, errors.New("memdb: unsupported query: " + query)
	case strings.Contains(upper, "WHERE ID ="):
		return s.queryByID(args)
	default:
		return s.queryAll(), nil
	}
}

func (s *store) queryAll() driver.Rows {
	items := make([]row, 0, len(s.order))
	for _, id := range s.order {
		items = append(items, s.rows[id])
	}
	return &memRows{columns: Columns, rows: items}
}

func (s *store) queryByID(args []driver.Value) (driver.Rows, error) {
	if len(args) != 1 {
		return nil, errors.New("memdb: lookup expects 1 bound value")
	}
	id, _ := args[0].(string)
	entry, ok := s.rows[id]
	if !ok {
		return &memRows{columns: Columns}, nil
	}
	return &memRows{columns: Columns, rows: []row{entry}}, nil
}
