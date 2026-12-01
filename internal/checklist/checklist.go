// Package checklist defines the executable cleanup manifest produced by a
// scan and consumed by the apply step.
package checklist

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

// Item lifecycle statuses.
const (
	StatusPending = "pending"
	StatusDone    = "done"
	StatusFailed  = "failed"
	StatusDrifted = "drifted"
)

// Item is a single actionable stale reference.
type Item struct {
	ID          string `json:"id"`
	File        string `json:"file"`
	Line        int    `json:"line"`
	Kind        string `json:"kind"` // config | env | task
	Matched     string `json:"matched"`
	Action      string `json:"action"` // replace
	ReplaceWith string `json:"replace_with"`
	Status      string `json:"status"`
	Error       string `json:"error,omitempty"`
}

// Checklist is the full cleanup manifest.
type Checklist struct {
	Version     int       `json:"version"`
	GeneratedAt time.Time `json:"generated_at"`
	Root        string    `json:"root"`
	OldKeys     []string  `json:"old_keys"`
	NewKey      string    `json:"new_key"`
	Items       []Item    `json:"items"`
}

// ItemID derives a stable identifier from file, line and matched pattern.
func ItemID(file string, line int, matched string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s:%d:%s", file, line, matched)))
	return hex.EncodeToString(sum[:8])
}

// Save writes the checklist as indented JSON.
func Save(path string, cl *Checklist) error {
	data, err := json.MarshalIndent(cl, "", "  ")
	if err != nil {
		return fmt.Errorf("checklist: marshal: %w", err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("checklist: write %s: %w", path, err)
	}
	return nil
}

// Load reads a checklist from disk.
func Load(path string) (*Checklist, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("checklist: read %s: %w", path, err)
	}
	var cl Checklist
	if err := json.Unmarshal(data, &cl); err != nil {
		return nil, fmt.Errorf("checklist: parse %s: %w", path, err)
	}
	return &cl, nil
}
