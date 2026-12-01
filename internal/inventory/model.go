// Package inventory defines the key inventory model and its persistence
// through database/sql. Records hold metadata and short fingerprints only;
// full key material is never stored.
package inventory

import "time"

// KeyRecord is one entry in the key inventory.
type KeyRecord struct {
	ID           string    `json:"id"`
	Service      string    `json:"service"`
	KeyID        string    `json:"keyId"`
	Purpose      string    `json:"purpose"`
	Algorithm    string    `json:"algorithm"`
	Version      int       `json:"version"`
	Owner        string    `json:"owner"`
	Environment  string    `json:"environment"`
	Fingerprint  string    `json:"fingerprint"`
	LastAccessed time.Time `json:"lastAccessed"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// View is the representation exposed to templates and API clients. It only
// carries the short fingerprint, never raw key material.
type View struct {
	ID           string `json:"id"`
	Service      string `json:"service"`
	KeyID        string `json:"keyId"`
	Purpose      string `json:"purpose"`
	Algorithm    string `json:"algorithm"`
	Version      int    `json:"version"`
	Owner        string `json:"owner"`
	Environment  string `json:"environment"`
	Fingerprint  string `json:"fingerprint"`
	LastAccessed string `json:"lastAccessed"`
	UpdatedAt    string `json:"updatedAt"`
}

const timeLayout = "2006-01-02 15:04:05 MST"

// View converts the stored record into its safe, display-only representation.
func (r KeyRecord) View() View {
	return View{
		ID:           r.ID,
		Service:      r.Service,
		KeyID:        r.KeyID,
		Purpose:      r.Purpose,
		Algorithm:    r.Algorithm,
		Version:      r.Version,
		Owner:        r.Owner,
		Environment:  r.Environment,
		Fingerprint:  r.Fingerprint,
		LastAccessed: r.LastAccessed.Format(timeLayout),
		UpdatedAt:    r.UpdatedAt.Format(timeLayout),
	}
}
