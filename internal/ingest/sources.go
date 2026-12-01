// Package ingest turns raw configuration, deployment and runtime evidence
// into normalized model.Evidence records.
package ingest

import (
	"fmt"

	"secretrotation/internal/model"
)

// ConfigFile is the accepted shape of a configuration snapshot document.
type ConfigFile struct {
	Kind       string        `json:"kind"`
	Origin     string        `json:"origin"`
	ObservedAt string        `json:"observed_at"`
	Entries    []ConfigEntry `json:"entries"`
}

// ConfigEntry describes one service's secret reference in configuration.
type ConfigEntry struct {
	Service  string      `json:"service"`
	Secret   string      `json:"secret"`
	Access   string      `json:"access"` // read, cache, derive
	CacheTTL int         `json:"cache_ttl_seconds,omitempty"`
	Refresh  string      `json:"refresh_mode,omitempty"`
	Derive   *DeriveSpec `json:"derive,omitempty"`
	Note     string      `json:"note,omitempty"`
}

// DeriveSpec describes derivation requested in config or deployment.
type DeriveSpec struct {
	Algorithm string `json:"algorithm"`
	Info      string `json:"info"`
	Salt      string `json:"salt"`
	Length    int    `json:"length"`
	Child     string `json:"child_secret"`
}

// DeploymentFile is the accepted shape of a deployment manifest document.
type DeploymentFile struct {
	Kind       string            `json:"kind"`
	Origin     string            `json:"origin"`
	ObservedAt string            `json:"observed_at"`
	Services   []DeploymentEntry `json:"services"`
}

// DeploymentEntry describes one service in a deployment manifest.
type DeploymentEntry struct {
	Service       string           `json:"service"`
	EnvSecrets    []EnvSecret      `json:"env_secrets"`
	VolumeSecrets []VolumeSecret   `json:"volume_secrets"`
	Cache         *model.CacheInfo `json:"cache,omitempty"`
	Derive        *DeriveSpec      `json:"derive,omitempty"`
	Note          string           `json:"note,omitempty"`
}

// EnvSecret is a secret exposed via an environment variable.
type EnvSecret struct {
	Name   string `json:"secret"`
	Target string `json:"env"`
}

// VolumeSecret is a secret mounted into the container filesystem.
type VolumeSecret struct {
	Name string `json:"secret"`
	Path string `json:"path"`
}

// RuntimeRecord is one line of a runtime log.
type RuntimeRecord struct {
	ObservedAt string           `json:"observed_at"`
	Service    string           `json:"service"`
	Action     string           `json:"action"`
	Secret     string           `json:"secret,omitempty"`
	Cache      *model.CacheInfo `json:"cache,omitempty"`
	Derive     *DeriveSpec      `json:"derive,omitempty"`
	Origin     string           `json:"origin,omitempty"`
	Note       string           `json:"note,omitempty"`
	Unknown    bool             `json:"unknown,omitempty"`
}

func usageFromAccess(access string) (model.UsageKind, error) {
	switch access {
	case "", "read", "direct":
		return model.UsageDirect, nil
	case "cache", "cached":
		return model.UsageCache, nil
	case "derive", "derived":
		return model.UsageDerived, nil
	default:
		return "", fmt.Errorf("unknown access mode %q", access)
	}
}
