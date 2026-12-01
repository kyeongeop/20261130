package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"keyrotation/internal/rotation"
)

// fileKeyStore persists key versions in a JSON file so the demo CLI keeps
// state across process invocations. It uses the same atomic temp-file +
// rename technique as the jsonstore driver.
type fileKeyStore struct {
	mu   sync.Mutex
	path string
	data fileKeyData
}

type fileKeyData struct {
	Next     int              `json:"next"`
	Versions []fileKeyVersion `json:"versions"`
}

type fileKeyVersion struct {
	Version   int    `json:"version"`
	Material  string `json:"material"`
	Active    bool   `json:"active"`
	ReadOpen  bool   `json:"read_open"`
	Destroyed bool   `json:"destroyed"`
}

func newFileKeyStore(path string) (*fileKeyStore, error) {
	s := &fileKeyStore{path: path, data: fileKeyData{Next: 1}}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &s.data); err != nil {
			return nil, fmt.Errorf("corrupt key file: %w", err)
		}
	}
	return s, nil
}

func (s *fileKeyStore) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *fileKeyStore) index(version int) int {
	for i := range s.data.Versions {
		if s.data.Versions[i].Version == version {
			return i
		}
	}
	return -1
}

func (s *fileKeyStore) Create(_ context.Context, material []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	version := s.data.Next
	s.data.Next++
	s.data.Versions = append(s.data.Versions, fileKeyVersion{
		Version:  version,
		Material: base64.StdEncoding.EncodeToString(material),
		ReadOpen: true,
	})
	return version, s.saveLocked()
}

func (s *fileKeyStore) Get(_ context.Context, version int) (*rotation.KeyVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := s.index(version)
	if idx < 0 {
		return nil, fmt.Errorf("key version %d not found", version)
	}
	return decodeVersion(s.data.Versions[idx])
}

func (s *fileKeyStore) SetActive(_ context.Context, version int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.index(version) < 0 {
		return fmt.Errorf("key version %d not found", version)
	}
	for i := range s.data.Versions {
		s.data.Versions[i].Active = s.data.Versions[i].Version == version
	}
	return s.saveLocked()
}

func (s *fileKeyStore) SetRead(_ context.Context, version int, open bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := s.index(version)
	if idx < 0 {
		return fmt.Errorf("key version %d not found", version)
	}
	if s.data.Versions[idx].Destroyed {
		return fmt.Errorf("key version %d is destroyed", version)
	}
	s.data.Versions[idx].ReadOpen = open
	return s.saveLocked()
}

func (s *fileKeyStore) Destroy(_ context.Context, version int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := s.index(version)
	if idx < 0 {
		return fmt.Errorf("key version %d not found", version)
	}
	s.data.Versions[idx].Material = ""
	s.data.Versions[idx].Destroyed = true
	s.data.Versions[idx].ReadOpen = false
	s.data.Versions[idx].Active = false
	return s.saveLocked()
}

func (s *fileKeyStore) List(_ context.Context) ([]*rotation.KeyVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*rotation.KeyVersion, 0, len(s.data.Versions))
	for _, v := range s.data.Versions {
		decoded, err := decodeVersion(v)
		if err != nil {
			return nil, err
		}
		out = append(out, decoded)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, nil
}

// seed inserts the initial active, readable version if the store is empty.
func (s *fileKeyStore) seed(ctx context.Context) error {
	if len(s.data.Versions) > 0 {
		return nil
	}
	material, err := rotation.GenerateKey()
	if err != nil {
		return err
	}
	if _, err := s.Create(ctx, material); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Versions[0].Active = true
	return s.saveLocked()
}

func decodeVersion(v fileKeyVersion) (*rotation.KeyVersion, error) {
	out := &rotation.KeyVersion{
		Version:   v.Version,
		Active:    v.Active,
		ReadOpen:  v.ReadOpen,
		Destroyed: v.Destroyed,
	}
	if !v.Destroyed && v.Material != "" {
		material, err := base64.StdEncoding.DecodeString(v.Material)
		if err != nil {
			return nil, err
		}
		out.Material = material
	}
	return out, nil
}
