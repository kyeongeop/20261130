package rotation

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"keyrotation/audit"
)

// AuditSink is intentionally write-only. Rotation code has no API with which
// it could rewrite or remove previously recorded audit events.
type AuditSink interface {
	Append(audit.Request, audit.Entry) (audit.Entry, error)
}

// Service serializes local key operations and records each one before changing
// state. A failed audit write therefore aborts the operation.
type Service struct {
	mu     sync.Mutex
	store  Store
	audit  AuditSink
	sealer *Sealer
	now    func() time.Time
	newKey func() ([]byte, error)
}

func NewService(store Store, sink AuditSink, sealer *Sealer) *Service {
	return &Service{
		store:  store,
		audit:  sink,
		sealer: sealer,
		now:    func() time.Time { return time.Now().UTC() },
		newKey: newKeyMaterial,
	}
}

func (s *Service) CreateKey(_ context.Context, req audit.Request, spec CreateSpec) (Metadata, error) {
	if err := audit.ValidateRequest(req); err != nil {
		return Metadata{}, err
	}
	id := strings.TrimSpace(spec.ID)
	if id == "" {
		return Metadata{}, errors.New("rotation: key id is required")
	}
	name := strings.TrimSpace(spec.Name)
	if name == "" {
		name = id
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.load()
	if err != nil {
		return Metadata{}, err
	}
	if _, exists := state.Keys[id]; exists {
		return Metadata{}, fmt.Errorf("rotation: key %q already exists", id)
	}
	material, err := s.newKey()
	if err != nil {
		return Metadata{}, err
	}
	sealed, err := s.seal(material)
	if err != nil {
		return Metadata{}, err
	}
	now := s.now()
	key := &Key{
		ID:             id,
		Name:           name,
		Status:         StatusActive,
		CurrentVersion: 1,
		NextVersion:    2,
		Versions: []Version{{
			Number:      1,
			Fingerprint: fingerprint(material),
			Sealed:      sealed,
			CreatedAt:   now,
		}},
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.record(req, audit.ActionCreateKey, id, map[string]any{
		"version": 1,
	}); err != nil {
		return Metadata{}, err
	}
	state.Keys[id] = key
	if err := s.store.Save(state); err != nil {
		return Metadata{}, err
	}
	return keyMetadata(key), nil
}

func (s *Service) ViewMetadata(_ context.Context, req audit.Request, keyID string) (Metadata, error) {
	if err := audit.ValidateRequest(req); err != nil {
		return Metadata{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.load()
	if err != nil {
		return Metadata{}, err
	}
	key, err := lookupKey(state, keyID)
	if err != nil {
		return Metadata{}, err
	}
	meta := keyMetadata(key)
	if err := s.record(req, audit.ActionViewMetadata, key.ID, map[string]any{
		"current_version": key.CurrentVersion,
		"versions":        len(key.Versions),
	}); err != nil {
		return Metadata{}, err
	}
	return meta, nil
}

func (s *Service) Rotate(_ context.Context, req audit.Request, keyID string) (ChangeResult, error) {
	if err := audit.ValidateRequest(req); err != nil {
		return ChangeResult{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.load()
	if err != nil {
		return ChangeResult{}, err
	}
	key, err := lookupKey(state, keyID)
	if err != nil {
		return ChangeResult{}, err
	}
	if key.Status == StatusDestroyed {
		return ChangeResult{}, ErrKeyDestroyed
	}
	if key.Status == StatusPaused {
		return ChangeResult{}, ErrKeyPaused
	}
	material, err := s.newKey()
	if err != nil {
		return ChangeResult{}, err
	}
	sealed, err := s.seal(material)
	if err != nil {
		return ChangeResult{}, err
	}
	oldVersion := key.CurrentVersion
	newVersion := key.NextVersion
	now := s.now()
	key.Versions = append(key.Versions, Version{
		Number:      newVersion,
		Fingerprint: fingerprint(material),
		Sealed:      sealed,
		CreatedAt:   now,
	})
	key.CurrentVersion = newVersion
	key.NextVersion++
	key.UpdatedAt = now
	if err := s.record(req, audit.ActionRotate, key.ID, map[string]any{
		"from_version": oldVersion,
		"to_version":   newVersion,
	}); err != nil {
		return ChangeResult{}, err
	}
	if err := s.store.Save(state); err != nil {
		return ChangeResult{}, err
	}
	return ChangeResult{
		Key:             keyMetadata(key),
		PreviousVersion: oldVersion,
		CurrentVersion:  newVersion,
	}, nil
}

func (s *Service) Pause(_ context.Context, req audit.Request, keyID string) (ChangeResult, error) {
	if err := audit.ValidateRequest(req); err != nil {
		return ChangeResult{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.load()
	if err != nil {
		return ChangeResult{}, err
	}
	key, err := lookupKey(state, keyID)
	if err != nil {
		return ChangeResult{}, err
	}
	if key.Status == StatusDestroyed {
		return ChangeResult{}, ErrKeyDestroyed
	}
	previous := key.Status
	key.Status = StatusPaused
	key.UpdatedAt = s.now()
	if err := s.record(req, audit.ActionPause, key.ID, map[string]any{
		"version":        key.CurrentVersion,
		"previous_state": previous,
	}); err != nil {
		return ChangeResult{}, err
	}
	if err := s.store.Save(state); err != nil {
		return ChangeResult{}, err
	}
	return ChangeResult{Key: keyMetadata(key), CurrentVersion: key.CurrentVersion}, nil
}

func (s *Service) Rollback(_ context.Context, req audit.Request, keyID string, version int) (ChangeResult, error) {
	if err := audit.ValidateRequest(req); err != nil {
		return ChangeResult{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.load()
	if err != nil {
		return ChangeResult{}, err
	}
	key, err := lookupKey(state, keyID)
	if err != nil {
		return ChangeResult{}, err
	}
	if key.Status == StatusDestroyed {
		return ChangeResult{}, ErrKeyDestroyed
	}
	target, err := lookupVersion(key, version)
	if err != nil {
		return ChangeResult{}, err
	}
	if target.Destroyed {
		return ChangeResult{}, ErrVersionDestroy
	}
	oldVersion := key.CurrentVersion
	key.CurrentVersion = version
	key.Status = StatusActive
	key.UpdatedAt = s.now()
	if err := s.record(req, audit.ActionRollback, key.ID, map[string]any{
		"from_version": oldVersion,
		"to_version":   version,
	}); err != nil {
		return ChangeResult{}, err
	}
	if err := s.store.Save(state); err != nil {
		return ChangeResult{}, err
	}
	return ChangeResult{
		Key:             keyMetadata(key),
		PreviousVersion: oldVersion,
		CurrentVersion:  version,
	}, nil
}

// Destroy removes key material. version == 0 destroys the entire key; a
// positive version destroys only that version.
func (s *Service) Destroy(_ context.Context, req audit.Request, keyID string, version int) (ChangeResult, error) {
	if err := audit.ValidateRequest(req); err != nil {
		return ChangeResult{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.load()
	if err != nil {
		return ChangeResult{}, err
	}
	key, err := lookupKey(state, keyID)
	if err != nil {
		return ChangeResult{}, err
	}
	if key.Status == StatusDestroyed {
		return ChangeResult{}, ErrKeyDestroyed
	}
	now := s.now()
	destroyed := 0
	if version == 0 {
		for i := range key.Versions {
			if !key.Versions[i].Destroyed {
				key.Versions[i].Destroyed = true
				key.Versions[i].DestroyedAt = now
				key.Versions[i].Sealed = ""
				destroyed++
			}
		}
		key.CurrentVersion = 0
		key.Status = StatusDestroyed
	} else {
		target, err := lookupVersion(key, version)
		if err != nil {
			return ChangeResult{}, err
		}
		if target.Destroyed {
			return ChangeResult{}, ErrVersionDestroy
		}
		target.Destroyed = true
		target.DestroyedAt = now
		target.Sealed = ""
		destroyed = 1
		if key.CurrentVersion == version {
			key.CurrentVersion = 0
			key.Status = StatusPaused
		}
	}
	key.UpdatedAt = now
	if err := s.record(req, audit.ActionDestroy, key.ID, map[string]any{
		"version":            version,
		"destroyed_versions": destroyed,
	}); err != nil {
		return ChangeResult{}, err
	}
	if err := s.store.Save(state); err != nil {
		return ChangeResult{}, err
	}
	return ChangeResult{
		Key:            keyMetadata(key),
		CurrentVersion: key.CurrentVersion,
		Destroyed:      destroyed,
	}, nil
}

func (s *Service) load() (Snapshot, error) {
	state, err := s.store.Load()
	if err != nil {
		return Snapshot{}, err
	}
	if state.Keys == nil {
		state.Keys = make(map[string]*Key)
	}
	if state.Schema == 0 {
		state.Schema = 1
	}
	return state, nil
}

func (s *Service) record(req audit.Request, action, keyID string, details map[string]any) error {
	if s.audit == nil {
		return errors.New("rotation: audit sink is not configured")
	}
	_, err := s.audit.Append(req, audit.Entry{
		Action:       action,
		Resource:     keyID,
		ResourceType: "key",
		Details:      details,
	})
	return err
}

func (s *Service) seal(material []byte) (string, error) {
	if s.sealer == nil {
		return "", errors.New("rotation: key cipher is not configured")
	}
	return s.sealer.seal(material)
}

func lookupKey(state Snapshot, keyID string) (*Key, error) {
	key, ok := state.Keys[strings.TrimSpace(keyID)]
	if !ok || key == nil {
		return nil, ErrNotFound
	}
	return key, nil
}

func lookupVersion(key *Key, version int) (*Version, error) {
	for i := range key.Versions {
		if key.Versions[i].Number == version {
			return &key.Versions[i], nil
		}
	}
	return nil, ErrNotFound
}

func keyMetadata(key *Key) Metadata {
	versions := make([]VersionMetadata, 0, len(key.Versions))
	for _, version := range key.Versions {
		versions = append(versions, VersionMetadata{
			Number:      version.Number,
			Fingerprint: version.Fingerprint,
			Active:      !version.Destroyed && version.Number == key.CurrentVersion,
			Destroyed:   version.Destroyed,
			CreatedAt:   version.CreatedAt,
			DestroyedAt: version.DestroyedAt,
		})
	}
	sort.SliceStable(versions, func(i, j int) bool {
		return versions[i].Number < versions[j].Number
	})
	return Metadata{
		ID:             key.ID,
		Name:           key.Name,
		Status:         key.Status,
		CurrentVersion: key.CurrentVersion,
		Versions:       versions,
		CreatedAt:      key.CreatedAt,
		UpdatedAt:      key.UpdatedAt,
	}
}
