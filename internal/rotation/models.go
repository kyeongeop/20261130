package rotation

import (
	"errors"
	"time"
)

const (
	VersionPublished = "published"
	VersionActive    = "active"
	VersionRetired   = "retired"

	RotationSwitching = "switching"
	RotationObserving = "observing"
	RotationCompleted = "completed"
	RotationFailed    = "failed"

	BatchPending   = "pending"
	BatchSucceeded = "succeeded"
	BatchFailed    = "failed"
)

var (
	ErrRotationInProgress    = errors.New("another rotation is already in progress")
	ErrObservationNotElapsed = errors.New("observation window has not elapsed")
	ErrRotationNotFailed     = errors.New("rotation is not in a failed state")
	ErrRotationNotObservable = errors.New("rotation is not observing")
	ErrRotationNotFound      = errors.New("rotation not found")
	ErrConsumerNotFound      = errors.New("consumer not found")
	ErrWritersSplit          = errors.New("writers are split across key versions")
	ErrFailedBatchUnhealthy  = errors.New("failed batch still has unhealthy consumers")
)

type KeyVersion struct {
	ID        int64      `json:"id"`
	KeyID     string     `json:"keyId"`
	Version   int        `json:"version"`
	Status    string     `json:"status"`
	MaskedKey string     `json:"maskedKey"`
	CreatedAt time.Time  `json:"createdAt"`
	RetiredAt *time.Time `json:"retiredAt,omitempty"`
}

type Consumer struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Healthy      bool     `json:"healthy"`
	WriteKeyID   string   `json:"writeKeyId"`
	WriteVersion int      `json:"writeVersion"`
	ReadKeyIDs   []string `json:"readKeyIds"`
	ReadVersions []int    `json:"readVersions"`
}

type RotationBatch struct {
	BatchNo     int        `json:"batchNo"`
	ConsumerIDs []string   `json:"consumerIds"`
	Status      string     `json:"status"`
	StartedAt   *time.Time `json:"startedAt,omitempty"`
	FinishedAt  *time.Time `json:"finishedAt,omitempty"`
	Error       string     `json:"error,omitempty"`
}

type Rotation struct {
	ID               string          `json:"id"`
	OldKeyID         string          `json:"oldKeyId"`
	OldVersion       int             `json:"oldVersion"`
	NewKeyID         string          `json:"newKeyId"`
	NewVersion       int             `json:"newVersion"`
	Status           string          `json:"status"`
	BatchSize        int             `json:"batchSize"`
	ObserveSeconds   int             `json:"observeSeconds"`
	TotalBatches     int             `json:"totalBatches"`
	CompletedBatches int             `json:"completedBatches"`
	FailedBatch      *int            `json:"failedBatch,omitempty"`
	ObserveUntil     *time.Time      `json:"observeUntil,omitempty"`
	Error            string          `json:"error,omitempty"`
	CreatedAt        time.Time       `json:"createdAt"`
	UpdatedAt        time.Time       `json:"updatedAt"`
	CompletedAt      *time.Time      `json:"completedAt,omitempty"`
	Batches          []RotationBatch `json:"batches"`
}

type AuditEvent struct {
	ID         int64     `json:"id"`
	At         time.Time `json:"at"`
	Type       string    `json:"type"`
	RotationID string    `json:"rotationId,omitempty"`
	Message    string    `json:"message"`
}

type State struct {
	ServerTime time.Time    `json:"serverTime"`
	Versions   []KeyVersion `json:"versions"`
	Consumers  []Consumer   `json:"consumers"`
	Rotations  []Rotation   `json:"rotations"`
	Audit      []AuditEvent `json:"audit"`
}

type ReadableKey struct {
	KeyID   string `json:"keyId"`
	Version int    `json:"version"`
	Status  string `json:"status"`
	Key     string `json:"key"`
}

type ConsumerKeyring struct {
	ConsumerID   string        `json:"consumerId"`
	WriteKeyID   string        `json:"writeKeyId"`
	WriteVersion int           `json:"writeVersion"`
	Readable     []ReadableKey `json:"readable"`
}

type StartOptions struct {
	BatchSize      int `json:"batchSize"`
	ObserveSeconds int `json:"observeSeconds"`
}
