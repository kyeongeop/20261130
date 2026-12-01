package rotation

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	sqlDriverName = "keyrotation-file"
	stateRowID    = "state"
)

const (
	sqlCreateTable = `CREATE TABLE IF NOT EXISTS key_console_state (
		id TEXT PRIMARY KEY,
		payload TEXT NOT NULL
	)`
	sqlSelectState = `SELECT payload FROM key_console_state WHERE id = ?`
	sqlInsertState = `INSERT INTO key_console_state (id, payload) VALUES (?, ?)`
	sqlUpdateState = `UPDATE key_console_state SET payload = ? WHERE id = ?`
)

var (
	sqlBackendsMu sync.Mutex
	sqlBackends   = map[string]*sqlBackend{}
)

type sqlBackend struct {
	mu   sync.RWMutex
	path string
	refs int
	rows map[string]string
}

type sqlFileFormat struct {
	Rows map[string]string `json:"rows"`
}

func init() {
	sql.Register(sqlDriverName, sqlFileDriver{})
}

func openSQLBackend(path string) (*sqlBackend, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	sqlBackendsMu.Lock()
	defer sqlBackendsMu.Unlock()
	if backend, ok := sqlBackends[abs]; ok {
		backend.refs++
		return backend, nil
	}
	backend := &sqlBackend{path: abs, rows: make(map[string]string), refs: 1}
	if err := backend.load(); err != nil {
		return nil, err
	}
	sqlBackends[abs] = backend
	return backend, nil
}

func releaseSQLBackend(backend *sqlBackend) error {
	sqlBackendsMu.Lock()
	defer sqlBackendsMu.Unlock()
	backend.refs--
	if backend.refs > 0 {
		return nil
	}
	err := backend.persist()
	delete(sqlBackends, backend.path)
	return err
}

func (b *sqlBackend) load() error {
	data, err := os.ReadFile(b.path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("rotation: read SQL fixture: %w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil
	}
	var file sqlFileFormat
	if err := json.Unmarshal(data, &file); err != nil {
		return fmt.Errorf("rotation: decode SQL fixture: %w", err)
	}
	if file.Rows != nil {
		b.rows = file.Rows
	}
	return nil
}

func (b *sqlBackend) persist() error {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.persistLocked()
}

// persistLocked requires the caller to hold at least a read lock. It snapshots
// rows before doing file IO so the backend lock can protect a consistent view.
func (b *sqlBackend) persistLocked() error {
	file := sqlFileFormat{Rows: make(map[string]string, len(b.rows))}
	for key, value := range b.rows {
		file.Rows[key] = value
	}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return fmt.Errorf("rotation: encode SQL fixture: %w", err)
	}
	_, statErr := os.Stat(filepath.Dir(b.path))
	if err := os.MkdirAll(filepath.Dir(b.path), 0o700); err != nil {
		return fmt.Errorf("rotation: create SQL fixture directory: %w", err)
	}
	if os.IsNotExist(statErr) {
		if err := os.Chmod(filepath.Dir(b.path), 0o700); err != nil {
			return fmt.Errorf("rotation: secure SQL fixture directory: %w", err)
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(b.path), ".key-state-*")
	if err != nil {
		return fmt.Errorf("rotation: create SQL fixture temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("rotation: write SQL fixture: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, b.path); err != nil {
		return fmt.Errorf("rotation: replace SQL fixture: %w", err)
	}
	return os.Chmod(b.path, 0o600)
}

type sqlFileDriver struct{}

func (sqlFileDriver) Open(dsn string) (driver.Conn, error) {
	backend, err := openSQLBackend(dsn)
	if err != nil {
		return nil, err
	}
	return &sqlFileConn{backend: backend}, nil
}

type sqlFileConn struct {
	backend *sqlBackend
	closed  bool
}

func (c *sqlFileConn) Prepare(query string) (driver.Stmt, error) {
	if _, err := classifySQL(query); err != nil {
		return nil, err
	}
	return &sqlFileStmt{conn: c, query: query}, nil
}

func (c *sqlFileConn) Close() error {
	if c.closed {
		return nil
	}
	c.closed = true
	return releaseSQLBackend(c.backend)
}

func (c *sqlFileConn) Begin() (driver.Tx, error) {
	return nil, errors.New("rotation: SQL fixture transactions are not supported")
}

func (c *sqlFileConn) Ping(context.Context) error { return nil }

func (c *sqlFileConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return c.exec(query, namedToValues(args))
}

func (c *sqlFileConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return c.query(query, namedToValues(args))
}

type sqlFileStmt struct {
	conn  *sqlFileConn
	query string
}

func (s *sqlFileStmt) Close() error  { return nil }
func (s *sqlFileStmt) NumInput() int { return -1 }

func (s *sqlFileStmt) Exec(args []driver.Value) (driver.Result, error) {
	return s.conn.exec(s.query, args)
}

func (s *sqlFileStmt) Query(args []driver.Value) (driver.Rows, error) {
	return s.conn.query(s.query, args)
}

type sqlFileRows struct {
	payload string
	read    bool
}

func (r *sqlFileRows) Columns() []string { return []string{"payload"} }
func (r *sqlFileRows) Close() error      { return nil }

func (r *sqlFileRows) Next(dest []driver.Value) error {
	if r.read {
		return io.EOF
	}
	r.read = true
	dest[0] = r.payload
	return nil
}

type sqlKind int

const (
	sqlCreate sqlKind = iota
	sqlSelect
	sqlInsert
	sqlUpdate
)

func classifySQL(query string) (sqlKind, error) {
	normalized := strings.Join(strings.Fields(query), " ")
	selectSQL := strings.Join(strings.Fields(sqlSelectState), " ")
	insertSQL := strings.Join(strings.Fields(sqlInsertState), " ")
	updateSQL := strings.Join(strings.Fields(sqlUpdateState), " ")
	switch {
	case strings.HasPrefix(strings.ToUpper(normalized), "CREATE TABLE IF NOT EXISTS KEY_CONSOLE_STATE"):
		return sqlCreate, nil
	case strings.EqualFold(normalized, selectSQL):
		return sqlSelect, nil
	case strings.EqualFold(normalized, insertSQL):
		return sqlInsert, nil
	case strings.EqualFold(normalized, updateSQL):
		return sqlUpdate, nil
	default:
		return 0, fmt.Errorf("rotation: unsupported SQL fixture statement %q", normalized)
	}
}

func namedToValues(args []driver.NamedValue) []driver.Value {
	out := make([]driver.Value, len(args))
	for i, arg := range args {
		out[i] = arg.Value
	}
	return out
}

func (c *sqlFileConn) exec(query string, args []driver.Value) (driver.Result, error) {
	kind, err := classifySQL(query)
	if err != nil {
		return nil, err
	}
	c.backend.mu.Lock()
	defer c.backend.mu.Unlock()
	switch kind {
	case sqlCreate:
		return sqlResult{affected: 0}, nil
	case sqlInsert:
		if len(args) != 2 {
			return nil, errors.New("rotation: SQL fixture insert expects 2 values")
		}
		id, ok := args[0].(string)
		if !ok {
			return nil, errors.New("rotation: SQL fixture id must be text")
		}
		payload, ok := args[1].(string)
		if !ok {
			return nil, errors.New("rotation: SQL fixture payload must be text")
		}
		if _, exists := c.backend.rows[id]; exists {
			return nil, errors.New("rotation: SQL fixture primary key conflict")
		}
		c.backend.rows[id] = payload
	case sqlUpdate:
		if len(args) != 2 {
			return nil, errors.New("rotation: SQL fixture update expects 2 values")
		}
		payload, ok := args[0].(string)
		if !ok {
			return nil, errors.New("rotation: SQL fixture payload must be text")
		}
		id, ok := args[1].(string)
		if !ok {
			return nil, errors.New("rotation: SQL fixture id must be text")
		}
		if _, exists := c.backend.rows[id]; !exists {
			return sqlResult{affected: 0}, nil
		}
		c.backend.rows[id] = payload
	default:
		return nil, errors.New("rotation: SQL fixture select is not executable")
	}
	if err := c.backend.persistLocked(); err != nil {
		return nil, err
	}
	return sqlResult{affected: 1}, nil
}

func (c *sqlFileConn) query(query string, args []driver.Value) (driver.Rows, error) {
	kind, err := classifySQL(query)
	if err != nil {
		return nil, err
	}
	if kind != sqlSelect || len(args) != 1 {
		return nil, errors.New("rotation: invalid SQL fixture select")
	}
	id, ok := args[0].(string)
	if !ok {
		return nil, errors.New("rotation: SQL fixture id must be text")
	}
	c.backend.mu.RLock()
	payload, exists := c.backend.rows[id]
	c.backend.mu.RUnlock()
	if !exists {
		return &sqlFileRows{read: true}, nil
	}
	return &sqlFileRows{payload: payload}, nil
}

type sqlResult struct {
	affected int64
}

func (r sqlResult) LastInsertId() (int64, error) { return 0, nil }
func (r sqlResult) RowsAffected() (int64, error) { return r.affected, nil }
