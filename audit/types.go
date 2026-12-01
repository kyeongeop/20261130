// Package audit implements an independent, append-only operational audit log.
package audit

import (
	"errors"
	"time"
)

const (
	ActionCreateKey    = "create_key"
	ActionViewMetadata = "view_metadata"
	ActionRotate       = "rotate"
	ActionPause        = "pause"
	ActionRollback     = "rollback"
	ActionDestroy      = "destroy"
)

var (
	ErrInvalidEntry = errors.New("audit: subject, reason, request_id, and action are required")
	ErrIntegrity    = errors.New("audit: append-only log integrity check failed")
)

// Entry is one immutable audit record. Hash covers every field except Hash
// itself; PreviousHash links this record to its predecessor.
type Entry struct {
	Sequence     uint64         `json:"sequence"`
	Timestamp    time.Time      `json:"timestamp"`
	Action       string         `json:"action"`
	Subject      string         `json:"subject"`
	Reason       string         `json:"reason"`
	RequestID    string         `json:"request_id"`
	Resource     string         `json:"resource"`
	ResourceType string         `json:"resource_type,omitempty"`
	Details      map[string]any `json:"details,omitempty"`
	PreviousHash string         `json:"previous_hash"`
	Hash         string         `json:"hash"`
}

// Request carries the non-optional accountability fields for an operation.
type Request struct {
	Subject   string
	Reason    string
	RequestID string
}
