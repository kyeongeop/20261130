package rules

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// Snapshot records one published version of the rule set.
type Snapshot struct {
	Version   int       `json:"version"`
	Rules     []Rule    `json:"rules"`
	Published time.Time `json:"published"`
	Note      string    `json:"note,omitempty"`
}

// StoreFile is the on-disk representation of the rule repository.
type StoreFile struct {
	Draft     []Rule     `json:"draft"`
	Active    []Rule     `json:"active"`
	ActiveVer int        `json:"activeVersion"`
	Snapshots []Snapshot `json:"snapshots"`
	UpdatedAt time.Time  `json:"updatedAt"`
}

// ErrNotPublishable is returned when a draft with validation errors is published.
var ErrNotPublishable = errors.New("草稿存在校验错误，不能发布为生效版本")

// Store is the concurrency-safe, file-backed rule repository.
type Store struct {
	mu   sync.RWMutex
	path string
	data StoreFile
}

// NewStore loads the repository from path, creating it with defaults if absent.
func NewStore(path string) (*Store, error) {
	s := &Store{path: path}
	raw, err := os.ReadFile(path)
	switch {
	case err == nil:
		if jerr := json.Unmarshal(raw, &s.data); jerr != nil {
			return nil, jerr
		}
		s.ensureSlices()
	case errors.Is(err, os.ErrNotExist):
		s.data = StoreFile{
			Draft:     defaultRules(),
			Active:    defaultRules(),
			ActiveVer: 1,
			Snapshots: []Snapshot{{
				Version: 1, Rules: defaultRules(),
				Published: time.Now(), Note: "初始内置规则",
			}},
			UpdatedAt: time.Now(),
		}
		if werr := s.persist(); werr != nil {
			return nil, werr
		}
	default:
		return nil, err
	}
	return s, nil
}

func (s *Store) ensureSlices() {
	if s.data.Draft == nil {
		s.data.Draft = []Rule{}
	}
	if s.data.Active == nil {
		s.data.Active = []Rule{}
	}
	if s.data.Snapshots == nil {
		s.data.Snapshots = []Snapshot{}
	}
}

// State returns a copy of the whole repository for API/UI consumption.
func (s *Store) State() StoreFile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneStore(s.data)
}

// DraftRules returns a copy of the draft rules.
func (s *Store) DraftRules() []Rule {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneRules(s.data.Draft)
}

// ActiveRules returns the currently effective rules.
func (s *Store) ActiveRules() []Rule {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneRules(s.data.Active)
}

// SaveDraft validates and replaces the draft. The active version is never
// touched; invalid drafts can be saved but cannot be published.
func (s *Store) SaveDraft(rules []Rule) (*Report, error) {
	report := Validate(rules)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Draft = cloneRules(rules)
	s.data.UpdatedAt = time.Now()
	if err := s.persist(); err != nil {
		return report, err
	}
	return report, nil
}

// Publish validates the draft and, only when it is error-free, makes it the
// active version and records a version snapshot.
func (s *Store) Publish(note string) (*Report, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	report := Validate(s.data.Draft)
	if !report.Publishable {
		return report, ErrNotPublishable
	}

	next := s.data.ActiveVer + 1
	snapshot := Snapshot{
		Version:   next,
		Rules:     cloneRules(s.data.Draft),
		Published: time.Now(),
		Note:      note,
	}
	s.data.Active = cloneRules(s.data.Draft)
	s.data.ActiveVer = next
	s.data.Snapshots = append(s.data.Snapshots, snapshot)
	if len(s.data.Snapshots) > 20 {
		s.data.Snapshots = s.data.Snapshots[len(s.data.Snapshots)-20:]
	}
	s.data.UpdatedAt = time.Now()
	if err := s.persist(); err != nil {
		return report, err
	}
	return report, nil
}

// Rollback replaces both draft and active with a previously published version.
func (s *Store) Rollback(version int) (*Report, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := sort.Search(len(s.data.Snapshots), func(i int) bool {
		return s.data.Snapshots[i].Version >= version
	})
	if idx >= len(s.data.Snapshots) || s.data.Snapshots[idx].Version != version {
		return nil, errors.New("版本不存在")
	}
	rules := cloneRules(s.data.Snapshots[idx].Rules)
	report := Validate(rules)
	if !report.Publishable {
		return report, ErrNotPublishable
	}
	s.data.Draft = cloneRules(rules)
	s.data.Active = cloneRules(rules)
	s.data.ActiveVer = version
	s.data.UpdatedAt = time.Now()
	if err := s.persist(); err != nil {
		return report, err
	}
	return report, nil
}

// persist writes the whole file atomically using bufio + os. Callers hold mu.
func (s *Store) persist() error {
	if dir := filepath.Dir(s.path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	tmp := s.path + ".tmp"
	file, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	writer := bufio.NewWriter(file)
	enc := json.NewEncoder(writer)
	enc.SetIndent("", "  ")
	if err := enc.Encode(&s.data); err != nil {
		file.Close()
		os.Remove(tmp)
		return err
	}
	if err := writer.Flush(); err != nil {
		file.Close()
		os.Remove(tmp)
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		os.Remove(tmp)
		return err
	}
	if err := file.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, s.path)
}

func cloneStore(in StoreFile) StoreFile {
	return StoreFile{
		Draft:     cloneRules(in.Draft),
		Active:    cloneRules(in.Active),
		ActiveVer: in.ActiveVer,
		Snapshots: cloneSnapshots(in.Snapshots),
		UpdatedAt: in.UpdatedAt,
	}
}

func cloneSnapshots(in []Snapshot) []Snapshot {
	out := make([]Snapshot, len(in))
	for i, snap := range in {
		out[i] = Snapshot{
			Version: snap.Version, Rules: cloneRules(snap.Rules),
			Published: snap.Published, Note: snap.Note,
		}
	}
	return out
}

func cloneRules(in []Rule) []Rule {
	out := make([]Rule, len(in))
	for i, rule := range in {
		cp := rule
		if rule.Exceptions != nil {
			cp.Exceptions = make([]Exception, len(rule.Exceptions))
			for j, ex := range rule.Exceptions {
				cp.Exceptions[j] = Exception{
					ContextPath: ex.ContextPath,
					Values:      append([]string(nil), ex.Values...),
				}
			}
		}
		out[i] = cp
	}
	return out
}
