// Package rotation implements audited key metadata, rotation, pause, rollback,
// and destruction operations for the local key rotation console.
package rotation

import (
	"errors"
	"time"
)

type KeyStatus string

const (
	StatusActive    KeyStatus = "active"
	StatusPaused    KeyStatus = "paused"
	StatusDestroyed KeyStatus = "destroyed"
)

var (
	ErrNotFound       = errors.New("rotation: key or version not found")
	ErrKeyPaused      = errors.New("rotation: key is paused; rollback or destroy it before rotating")
	ErrKeyDestroyed   = errors.New("rotation: key is destroyed")
	ErrVersionDestroy = errors.New("rotation: key version is destroyed")
)

// Key is the persisted key lifecycle record. Version material is sealed; it is
// never returned by metadata operations.
type Key struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Status         KeyStatus `json:"status"`
	CurrentVersion int       `json:"current_version"`
	NextVersion    int       `json:"next_version"`
	Versions       []Version `json:"versions"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type Version struct {
	Number      int       `json:"number"`
	Fingerprint string    `json:"fingerprint"`
	Sealed      string    `json:"sealed,omitempty"`
	Destroyed   bool      `json:"destroyed"`
	CreatedAt   time.Time `json:"created_at"`
	DestroyedAt time.Time `json:"destroyed_at,omitempty"`
}

// Snapshot is the complete local key store state.
type Snapshot struct {
	Schema int             `json:"schema"`
	Keys   map[string]*Key `json:"keys"`
}

// Store is the persistence boundary. Implementations must be local: the
// console does not depend on any external service.
type Store interface {
	Load() (Snapshot, error)
	Save(Snapshot) error
}

type VersionMetadata struct {
	Number      int       `json:"number"`
	Fingerprint string    `json:"fingerprint"`
	Active      bool      `json:"active"`
	Destroyed   bool      `json:"destroyed"`
	CreatedAt   time.Time `json:"created_at"`
	DestroyedAt time.Time `json:"destroyed_at,omitempty"`
}

// Metadata is safe to display and export. It contains no raw or sealed key
// material.
type Metadata struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	Status         KeyStatus         `json:"status"`
	CurrentVersion int               `json:"current_version,omitempty"`
	Versions       []VersionMetadata `json:"versions"`
	CreatedAt      time.Time         `json:"created_at"`
	UpdatedAt      time.Time         `json:"updated_at"`
}

type CreateSpec struct {
	ID   string
	Name string
}

type ChangeResult struct {
	Key             Metadata `json:"key"`
	PreviousVersion int      `json:"previous_version,omitempty"`
	CurrentVersion  int      `json:"current_version,omitempty"`
	Destroyed       int      `json:"destroyed_versions,omitempty"`
}
