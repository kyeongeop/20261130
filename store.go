package ruleexplain

import (
	"encoding/json"
	"os"
)

// AlertStore persists alert-time explanation snapshots as JSON. Append never
// rewrites existing alerts, which is what preserves old explanations after a
// rule revision is deployed.
type AlertStore struct {
	Path string
}

// NewAlertStore creates a store backed by path. The file is created when the
// first alert is appended.
func NewAlertStore(path string) *AlertStore {
	return &AlertStore{Path: path}
}

// Load returns all stored alerts. A missing file is an empty history.
func (s *AlertStore) Load() ([]Alert, error) {
	if s == nil || s.Path == "" {
		return nil, &StorageError{Message: "alert store path is required"}
	}

	data, err := os.ReadFile(s.Path)
	if err != nil {
		if os.IsNotExist(err) {
			return []Alert{}, nil
		}
		return nil, &StorageError{Message: "read alerts: " + err.Error()}
	}

	alerts := []Alert{}
	if err := json.Unmarshal(data, &alerts); err != nil {
		return nil, &StorageError{Message: "decode alerts: " + err.Error()}
	}
	return alerts, nil
}

// Append adds alerts while preserving every previously stored explanation. A
// duplicate alert ID is rejected so a later rule cannot overwrite history.
func (s *AlertStore) Append(alerts ...Alert) error {
	if s == nil || s.Path == "" {
		return &StorageError{Message: "alert store path is required"}
	}
	if len(alerts) == 0 {
		return nil
	}

	existing, err := s.Load()
	if err != nil {
		return err
	}

	ids := make(map[string]bool, len(existing)+len(alerts))
	for _, alert := range existing {
		ids[alert.ID] = true
	}
	for _, alert := range alerts {
		if alert.ID == "" {
			return &StorageError{Message: "alert id is required"}
		}
		if ids[alert.ID] {
			return &StorageError{Message: "alert already stored: " + alert.ID}
		}
		ids[alert.ID] = true
	}

	combined := make([]Alert, 0, len(existing)+len(alerts))
	combined = append(combined, existing...)
	combined = append(combined, alerts...)

	data, err := json.MarshalIndent(combined, "", "  ")
	if err != nil {
		return &StorageError{Message: "encode alerts: " + err.Error()}
	}
	data = append(data, '\n')

	temporaryPath := s.Path + ".tmp"
	if err := os.WriteFile(temporaryPath, data, 0o600); err != nil {
		return &StorageError{Message: "write alerts: " + err.Error()}
	}
	if err := os.Rename(temporaryPath, s.Path); err != nil {
		_ = os.Remove(temporaryPath)
		return &StorageError{Message: "replace alerts: " + err.Error()}
	}
	return nil
}

// StorageError reports an alert history persistence failure.
type StorageError struct {
	Message string
}

func (e *StorageError) Error() string {
	return e.Message
}
