package jsonstore

import (
	"context"
	"database/sql"
	"database/sql/driver"
)

// DriverName is the name under which the driver registers itself with
// database/sql.
const DriverName = "jsonstore"

func init() {
	sql.Register(DriverName, &sqlDriver{})
}

type sqlDriver struct{}

var (
	_ driver.Driver          = sqlDriver{}
	_ driver.Conn            = (*conn)(nil)
	_ driver.ExecerContext   = (*conn)(nil)
	_ driver.QueryerContext  = (*conn)(nil)
	_ driver.ConnBeginTx     = (*conn)(nil)
	_ driver.SessionResetter = (*conn)(nil)
)

// Open implements driver.Driver. The DSN is simply the path to the JSON file.
func (sqlDriver) Open(dsn string) (driver.Conn, error) {
	backend, err := open(dsn)
	if err != nil {
		return nil, err
	}
	return &conn{backend: backend}, nil
}

// conn implements driver.Conn and the optional Execer/Queryer interfaces so
// statements do not need to be prepared separately.
type conn struct {
	backend *DB
	closed  bool
	inTx    bool
}

func (c *conn) Prepare(query string) (driver.Stmt, error) {
	return &stmt{conn: c, query: query}, nil
}

func (c *conn) Close() error {
	if c.closed {
		return nil
	}
	c.closed = true
	return c.backend.release()
}

// ResetSession implements driver.SessionResetter so database/sql can reuse one
// physical connection while keeping transaction ownership consistent.
func (c *conn) ResetSession(_ context.Context) error {
	c.inTx = false
	c.closed = false
	return nil
}

func (c *conn) Begin() (driver.Tx, error) {
	return c.beginTx(context.Background())
}

func (c *conn) BeginTx(ctx context.Context, _ driver.TxOptions) (driver.Tx, error) {
	return c.beginTx(ctx)
}

func (c *conn) beginTx(ctx context.Context) (driver.Tx, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c.inTx {
		return nil, errNestedTx
	}
	c.backend.mu.Lock()
	c.inTx = true
	c.backend.txActive = true
	c.backend.snapshot = deepCopyTables(c.backend.tables)
	c.backend.seqSnap = deepCopySeq(c.backend.seq)
	return &tx{conn: c}, nil
}

type tx struct {
	conn *conn
	done bool
}

var _ driver.Tx = (*tx)(nil)

func (t *tx) Commit() error {
	if t.done {
		return errTxClosed
	}
	t.done = true
	t.conn.inTx = false
	t.conn.backend.txActive = false
	t.conn.backend.snapshot = nil
	t.conn.backend.seqSnap = nil
	t.conn.backend.mu.Unlock()
	return t.conn.backend.persist()
}

func (t *tx) Rollback() error {
	if t.done {
		return errTxClosed
	}
	t.done = true
	t.conn.inTx = false
	t.conn.backend.txActive = false
	t.conn.backend.tables = t.conn.backend.snapshot
	t.conn.backend.seq = t.conn.backend.seqSnap
	t.conn.backend.snapshot = nil
	t.conn.backend.seqSnap = nil
	t.conn.backend.mu.Unlock()
	return nil
}

// ExecContext implements driver.ExecerContext.
func (c *conn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	plan, err := parse(query)
	if err != nil {
		return nil, err
	}
	values, err := namedValues(args)
	if err != nil {
		return nil, err
	}
	return c.backend.exec(plan, values, !c.backend.txActive)
}

// QueryContext implements driver.QueryerContext.
func (c *conn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	plan, err := parse(query)
	if err != nil {
		return nil, err
	}
	values, err := namedValues(args)
	if err != nil {
		return nil, err
	}
	return c.backend.query(plan, values, !c.backend.txActive)
}

// CheckNamedValue implements driver.NamedValueChecker, accepting the value
// types used by the application and letting database/sql convert the rest.
func (c *conn) CheckNamedValue(nv *driver.NamedValue) error {
	return checkNamedValue(nv)
}
