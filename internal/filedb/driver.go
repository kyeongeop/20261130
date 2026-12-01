// Package filedb is a small database/sql driver backed by a JSON file.
//
// The dependency console must stay on the Go standard library, so no
// third-party SQL driver is imported. This driver implements just the SQL
// surface the console needs (parameterized INSERT, equality-filtered SELECT,
// COUNT and DELETE) on top of a single JSON document, giving the rest of the
// codebase a normal *sql.DB with prepared statements.
package filedb

import (
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

const driverName = "filedb"

// Columns is the fixed schema of the evidence table, in storage order.
var Columns = []string{
	"id", "source", "origin", "observed_at", "service",
	"secret", "action", "usage", "payload",
}

type row map[string]string

type document struct {
	Evidence []row `json:"evidence"`
}

type fileDB struct {
	mu   sync.Mutex
	path string
	rows []row
}

var (
	driverMu sync.Mutex
	dbs      = map[string]*fileDB{}
)

func init() {
	sql.Register(driverName, &filedbDriver{})
}

type filedbDriver struct{}

func (d *filedbDriver) Open(dsn string) (driver.Conn, error) {
	driverMu.Lock()
	defer driverMu.Unlock()
	if db, ok := dbs[dsn]; ok {
		return &conn{db: db}, nil
	}
	db := &fileDB{path: dsn}
	if err := db.load(); err != nil {
		return nil, err
	}
	dbs[dsn] = db
	return &conn{db: db}, nil
}

func (db *fileDB) load() error {
	data, err := os.ReadFile(db.path)
	if errors.Is(err, os.ErrNotExist) {
		db.rows = nil
		return nil
	}
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	var doc document
	if err := jsonUnmarshal(data, &doc); err != nil {
		return fmt.Errorf("filedb: parse %s: %w", db.path, err)
	}
	db.rows = doc.Evidence
	return nil
}

func (db *fileDB) persist() error {
	doc := document{Evidence: db.rows}
	data, err := jsonMarshalIndent(doc)
	if err != nil {
		return err
	}
	dir := filepath.Dir(db.path)
	tmp, err := os.CreateTemp(dir, ".filedb-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, db.path)
}
