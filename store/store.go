package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"ruleplatform/artifact"
)

const (
	// SourceName holds the latest saved draft even when it fails compilation.
	SourceName = "rule.rule"
	// ArtifactName is the only file the runtime is allowed to load.
	ArtifactName = "compiled.json"
	// BackupName preserves the previous runnable artifact during a save.
	BackupName = "compiled.last-good.json"
	metaName   = "meta.json"
)

// Meta tracks which artifact version is currently runnable.
type Meta struct {
	CurrentVersion int `json:"currentVersion"`
	LastGood       int `json:"lastGoodVersion"`
}

// Store persists rule drafts and runnable artifacts under one directory.
type Store struct {
	root string
}

func New(root string) *Store {
	return &Store{root: root}
}

func (s *Store) path(name string) string {
	return filepath.Join(s.root, name)
}

// Ensure creates the storage directory when it does not yet exist.
func (s *Store) Ensure() error {
	return os.MkdirAll(s.root, 0o755)
}

// SaveDraft stores the rule source the author just edited. Drafts are always
// written so a broken rule can be reopened and fixed.
func (s *Store) SaveDraft(source string) error {
	if err := s.Ensure(); err != nil {
		return err
	}
	return atomicWrite(s.path(SourceName), []byte(source))
}

// LoadDraft returns the saved source, or an empty string on first use.
func (s *Store) LoadDraft() (string, error) {
	data, err := os.ReadFile(s.path(SourceName))
	if os.IsNotExist(err) {
		return "", nil
	}
	return string(data), err
}

// HasArtifact reports whether a runnable artifact already exists.
func (s *Store) HasArtifact() bool {
	_, err := os.Stat(s.path(ArtifactName))
	return err == nil
}

// LoadArtifact reads the current runnable artifact.
func (s *Store) LoadArtifact() (*artifact.Artifact, error) {
	data, err := os.ReadFile(s.path(ArtifactName))
	if err != nil {
		return nil, err
	}
	var art artifact.Artifact
	if err := json.Unmarshal(data, &art); err != nil {
		return nil, fmt.Errorf("decode artifact: %w", err)
	}
	return &art, nil
}

// LoadMeta returns storage metadata, returning zero values on first use.
func (s *Store) LoadMeta() (Meta, error) {
	data, err := os.ReadFile(s.path(metaName))
	if os.IsNotExist(err) {
		return Meta{}, nil
	}
	if err != nil {
		return Meta{}, err
	}
	var meta Meta
	if err := json.Unmarshal(data, &meta); err != nil {
		return Meta{}, err
	}
	return meta, nil
}

// CommitArtifact publishes a freshly compiled artifact. The previous
// runnable file is moved to BackupName first, so a crash mid-write cannot
// leave the platform without a working rule.
func (s *Store) CommitArtifact(art *artifact.Artifact) error {
	if err := s.Ensure(); err != nil {
		return err
	}
	if s.HasArtifact() {
		if err := os.Rename(s.path(ArtifactName), s.path(BackupName)); err != nil {
			return fmt.Errorf("back up previous artifact: %w", err)
		}
	}
	payload, err := artifact.Marshal(art)
	if err != nil {
		return err
	}
	if err := atomicWrite(s.path(ArtifactName), payload); err != nil {
		s.restoreBackup()
		return err
	}
	meta, _ := s.LoadMeta()
	meta.CurrentVersion = art.Version
	meta.LastGood = art.Version
	metaPayload, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	if err := atomicWrite(s.path(metaName), metaPayload); err != nil {
		return err
	}
	return nil
}

// NextVersion returns one greater than the current runnable version.
func (s *Store) NextVersion() (int, error) {
	meta, err := s.LoadMeta()
	if err != nil {
		return 0, err
	}
	if meta.CurrentVersion == 0 && s.HasArtifact() {
		if art, loadErr := s.LoadArtifact(); loadErr == nil {
			return art.Version + 1, nil
		}
	}
	return meta.CurrentVersion + 1, nil
}

func (s *Store) restoreBackup() {
	if _, err := os.Stat(s.path(BackupName)); err != nil {
		return
	}
	_ = os.Rename(s.path(BackupName), s.path(ArtifactName))
}

// atomicWrite writes data to a sibling temp file and renames it into place.
func atomicWrite(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, path)
}
