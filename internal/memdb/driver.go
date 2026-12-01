// Package memdb is a small, self-contained database/sql driver backed by an
// in-memory table. The project is restricted to the standard library, so no
// third-party SQL driver can be imported; this driver implements just enough of
// the driver surface to back the key inventory queries.
package memdb

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"sync"
)

const driverName = "keyrotator-memdb"

var (
	registryMu sync.Mutex
	registry   = map[string]*store{}
)

func register() {
	// sql.Register panics on duplicate names; register once per process.
	for _, name := range sql.Drivers() {
		if name == driverName {
			return
		}
	}
	sql.Register(driverName, &memDriver{})
}

// Open returns the named in-memory database, creating it on first use.
func Open(name string) (*sql.DB, error) {
	register()
	registryMu.Lock()
	if _, ok := registry[name]; !ok {
		registry[name] = newStore()
	}
	registryMu.Unlock()
	return sql.Open(driverName, name)
}

type memDriver struct{}

func (d *memDriver) Open(dataSourceName string) (driver.Conn, error) {
	registryMu.Lock()
	db, ok := registry[dataSourceName]
	registryMu.Unlock()
	if !ok {
		return nil, errors.New("memdb: unknown data source " + dataSourceName)
	}
	return &memConn{db: db}, nil
}

var (
	_ driver.Pinger  = (*memConn)(nil)
	_ driver.Execer  = (*memConn)(nil)
	_ driver.Queryer = (*memConn)(nil)
)

type memConn struct {
	db *store
}

func (c *memConn) Prepare(query string) (driver.Stmt, error) {
	return &memStmt{conn: c, query: normalize(query)}, nil
}

func (c *memConn) Close() error { return nil }

func (c *memConn) Begin() (driver.Tx, error) { return noopTx{}, nil }

func (c *memConn) Ping(context.Context) error { return nil }

func (c *memConn) Exec(query string, args []driver.Value) (driver.Result, error) {
	return c.db.exec(normalize(query), args)
}

func (c *memConn) Query(query string, args []driver.Value) (driver.Rows, error) {
	return c.db.query(normalize(query), args)
}

type memStmt struct {
	conn  *memConn
	query string
}

func (s *memStmt) Close() error  { return nil }
func (s *memStmt) NumInput() int { return -1 }

func (s *memStmt) Exec(args []driver.Value) (driver.Result, error) {
	return s.conn.db.exec(s.query, args)
}

func (s *memStmt) Query(args []driver.Value) (driver.Rows, error) {
	return s.conn.db.query(s.query, args)
}

type noopTx struct{}

func (noopTx) Commit() error   { return nil }
func (noopTx) Rollback() error { return nil }
