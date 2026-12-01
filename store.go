package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// state 是服务的全部持久化状态。
type state struct {
	Versions map[string]map[string]*Version `json:"versions"` // pkg -> version -> Version
	Releases map[string]*Release            `json:"releases"` // id -> Release
	Nodes    map[string]*NodeState          `json:"nodes"`    // node|pkg -> NodeState
	Seq      int                            `json:"seq"`
}

func newState() *state {
	return &state{
		Versions: map[string]map[string]*Version{},
		Releases: map[string]*Release{},
		Nodes:    map[string]*NodeState{},
	}
}

// Store 负责状态读写与落盘。
type Store struct {
	mu    sync.Mutex
	path  string
	state *state
}

func openStore(path string) (*Store, error) {
	s := &Store{path: path, state: newState()}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if len(data) > 0 {
		if err := json.Unmarshal(data, s.state); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// save 必须在持有锁的情况下调用。
func (s *Store) save() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// withLock 串行化所有读写并在返回前落盘（仅写操作传 write=true）。
func (s *Store) withLock(write bool, fn func(st *state) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := fn(s.state); err != nil {
		return err
	}
	if write {
		return s.save()
	}
	return nil
}
