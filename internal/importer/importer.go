// Package importer loads service configuration files into the key inventory.
// Raw secrets are only read long enough to compute a short fingerprint and are
// never retained on the resulting records.
package importer

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"keyrotator/internal/inventory"
	"keyrotator/internal/security"
)

// ServiceConfig is the on-disk shape of a service configuration file.
type ServiceConfig struct {
	Service     string      `json:"service"`
	Environment string      `json:"environment"`
	Keys        []ConfigKey `json:"keys"`
}

// ConfigKey describes one key entry inside a service configuration.
type ConfigKey struct {
	ID        string `json:"id"`
	Purpose   string `json:"purpose"`
	Algorithm string `json:"algorithm"`
	Version   int    `json:"version"`
	Owner     string `json:"owner"`
	Secret    string `json:"secret"`
}

// Report summarizes one import run.
type Report struct {
	Files    []string `json:"files"`
	Upserted int      `json:"upserted"`
	Skipped  int      `json:"skipped"`
}

// Importer imports configuration files into an inventory repository.
type Importer struct {
	repo *inventory.Repository
	now  func() time.Time
}

// New builds an Importer backed by the given repository.
func New(repo *inventory.Repository) *Importer {
	return &Importer{repo: repo, now: func() time.Time { return time.Now().UTC() }}
}

// ImportDir imports every *.json file found directly inside dir.
func (i *Importer) ImportDir(dir string) (Report, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Report{}, fmt.Errorf("importer: read directory %s: %w", dir, err)
	}
	report := Report{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		count, err := i.importFile(path)
		if err != nil {
			return report, err
		}
		report.Files = append(report.Files, path)
		report.Upserted += count
	}
	return report, nil
}

func (i *Importer) importFile(path string) (int, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, fmt.Errorf("importer: open %s: %w", path, err)
	}
	defer file.Close()
	return i.importReader(file)
}

func (i *Importer) importReader(reader io.Reader) (int, error) {
	var config ServiceConfig
	decoder := json.NewDecoder(reader)
	if err := decoder.Decode(&config); err != nil {
		return 0, fmt.Errorf("importer: decode config: %w", err)
	}
	if err := validate(config); err != nil {
		return 0, err
	}

	importedAt := i.now()
	for _, key := range config.Keys {
		record := buildRecord(config, key, importedAt)
		if err := i.repo.Upsert(record); err != nil {
			return 0, err
		}
	}
	return len(config.Keys), nil
}

func validate(config ServiceConfig) error {
	if strings.TrimSpace(config.Service) == "" {
		return errorsEmpty("service")
	}
	if strings.TrimSpace(config.Environment) == "" {
		return errorsEmpty("environment")
	}
	if len(config.Keys) == 0 {
		return fmt.Errorf("importer: service %s declares no keys", config.Service)
	}
	for _, key := range config.Keys {
		if strings.TrimSpace(key.ID) == "" {
			return errorsEmpty("key id")
		}
		if strings.TrimSpace(key.Purpose) == "" {
			return fmt.Errorf("importer: key %s missing purpose", key.ID)
		}
		if strings.TrimSpace(key.Algorithm) == "" {
			return fmt.Errorf("importer: key %s missing algorithm", key.ID)
		}
		if strings.TrimSpace(key.Owner) == "" {
			return fmt.Errorf("importer: key %s missing owner", key.ID)
		}
		if strings.TrimSpace(key.Secret) == "" {
			return fmt.Errorf("importer: key %s missing secret", key.ID)
		}
		if key.Version < 0 {
			return fmt.Errorf("importer: key %s has negative version", key.ID)
		}
	}
	return nil
}

func errorsEmpty(field string) error {
	return fmt.Errorf("importer: missing required field %s", field)
}

func buildRecord(config ServiceConfig, key ConfigKey, at time.Time) inventory.KeyRecord {
	// The fingerprint is derived immediately; the raw secret never leaves this
	// function and is not referenced by the returned record.
	fingerprint := security.Fingerprint(key.Secret)
	return inventory.KeyRecord{
		ID:           security.StableID(config.Service, key.ID),
		Service:      config.Service,
		KeyID:        key.ID,
		Purpose:      key.Purpose,
		Algorithm:    key.Algorithm,
		Version:      key.Version,
		Owner:        key.Owner,
		Environment:  config.Environment,
		Fingerprint:  fingerprint,
		LastAccessed: at,
		UpdatedAt:    at,
	}
}
