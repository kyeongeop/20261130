package rotation

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// SQLStore persists the key console snapshot through database/sql. The bundled
// driver is a local JSON fixture, so no external database or module is needed.
type SQLStore struct {
	db *sql.DB
}

func OpenSQLStore(path string) (*SQLStore, error) {
	db, err := sql.Open(sqlDriverName, path)
	if err != nil {
		return nil, fmt.Errorf("rotation: open SQL fixture: %w", err)
	}
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("rotation: ping SQL fixture: %w", err)
	}
	store := &SQLStore{db: db}
	if err := store.init(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

func (s *SQLStore) init() error {
	if _, err := s.db.Exec(sqlCreateTable); err != nil {
		return fmt.Errorf("rotation: initialize key state table: %w", err)
	}
	return nil
}

func (s *SQLStore) Close() error {
	if s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *SQLStore) Load() (Snapshot, error) {
	var payload string
	err := s.db.QueryRow(sqlSelectState, stateRowID).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return Snapshot{Schema: 1, Keys: map[string]*Key{}}, nil
	}
	if err != nil {
		return Snapshot{}, fmt.Errorf("rotation: load key state: %w", err)
	}
	var snapshot Snapshot
	if err := json.Unmarshal([]byte(payload), &snapshot); err != nil {
		return Snapshot{}, fmt.Errorf("rotation: decode key state: %w", err)
	}
	if snapshot.Keys == nil {
		snapshot.Keys = map[string]*Key{}
	}
	return snapshot, nil
}

func (s *SQLStore) Save(snapshot Snapshot) error {
	if snapshot.Schema == 0 {
		snapshot.Schema = 1
	}
	if snapshot.Keys == nil {
		snapshot.Keys = map[string]*Key{}
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return fmt.Errorf("rotation: encode key state: %w", err)
	}
	result, err := s.db.Exec(sqlUpdateState, string(data), stateRowID)
	if err != nil {
		return fmt.Errorf("rotation: save key state: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected > 0 {
		return nil
	}
	if _, err := s.db.Exec(sqlInsertState, stateRowID, string(data)); err != nil {
		return fmt.Errorf("rotation: insert key state: %w", err)
	}
	return nil
}
