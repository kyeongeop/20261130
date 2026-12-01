package model

import "encoding/json"

// UsageKind classifies how a service consumes a secret.
type UsageKind string

const (
	// UsageDirect means the service reads the secret value directly.
	UsageDirect UsageKind = "direct"
	// UsageCache means the service holds a cached copy of the secret.
	UsageCache UsageKind = "cache"
	// UsageDerived means the service consumes material derived from the secret.
	UsageDerived UsageKind = "derived"
)

// SourceKind identifies where a piece of evidence came from.
type SourceKind string

const (
	SourceConfig     SourceKind = "config"
	SourceDeployment SourceKind = "deployment"
	SourceRuntime    SourceKind = "runtime"
)

// CacheInfo describes a cached secret copy.
type CacheInfo struct {
	TTLSeconds   int    `json:"ttl_seconds,omitempty"`
	RefreshMode  string `json:"refresh_mode,omitempty"`
	WarmOnBoot   bool   `json:"warm_on_boot,omitempty"`
	LastObserved string `json:"last_observed,omitempty"`
}

// DerivationInfo describes derived key material produced from a parent secret.
type DerivationInfo struct {
	Algorithm   string `json:"algorithm"`
	Info        string `json:"info,omitempty"`
	Salt        string `json:"salt,omitempty"`
	Length      int    `json:"length,omitempty"`
	DerivedFrom string `json:"derived_from,omitempty"`
	ChildSecret string `json:"child_secret,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

// Evidence is a normalized fact about a service/secret relationship.
type Evidence struct {
	ID          string          `json:"id"`
	Source      SourceKind      `json:"source"`
	Origin      string          `json:"origin"`
	ObservedAt  string          `json:"observed_at"`
	Service     string          `json:"service"`
	Secret      string          `json:"secret,omitempty"`
	Action      string          `json:"action,omitempty"`
	Usage       UsageKind       `json:"usage,omitempty"`
	Cache       *CacheInfo      `json:"cache,omitempty"`
	Derivation  *DerivationInfo `json:"derivation,omitempty"`
	Fingerprint string          `json:"fingerprint,omitempty"`
	Note        string          `json:"note,omitempty"`
	Raw         json.RawMessage `json:"raw,omitempty"`
}

// ServiceNode represents a deployed service discovered in evidence.
type ServiceNode struct {
	Name           string   `json:"name"`
	Status         string   `json:"status"` // "known" or "unknown"
	Sources        []string `json:"sources"`
	Secrets        []string `json:"secrets"`
	UnknownReasons []string `json:"unknown_reasons,omitempty"`
}

// SecretNode represents a secret or derived key material.
type SecretNode struct {
	Name    string   `json:"name"`
	Derived bool     `json:"derived"`
	Parents []string `json:"parents,omitempty"`
	Sources []string `json:"sources"`
}

// ServiceEdge connects a service to a secret with classified usage.
type ServiceEdge struct {
	Service        string          `json:"service"`
	Secret         string          `json:"secret"`
	Primary        UsageKind       `json:"primary"`
	Usages         []UsageKind     `json:"usages"`
	Status         string          `json:"status"` // "known" or "unknown"
	EvidenceIDs    []string        `json:"evidence_ids"`
	Cache          *CacheInfo      `json:"cache,omitempty"`
	Derivation     *DerivationInfo `json:"derivation,omitempty"`
	UnknownReasons []string        `json:"unknown_reasons,omitempty"`
}

// DerivationEdge connects a parent secret to derived child material.
type DerivationEdge struct {
	Parent      string   `json:"parent"`
	Child       string   `json:"child"`
	Algorithm   string   `json:"algorithm"`
	Info        string   `json:"info,omitempty"`
	Fingerprint string   `json:"fingerprint,omitempty"`
	EvidenceIDs []string `json:"evidence_ids"`
}

// Graph is the full secret dependency graph.
type Graph struct {
	GeneratedAt  string           `json:"generated_at"`
	Secrets      []SecretNode     `json:"secrets"`
	Services     []ServiceNode    `json:"services"`
	Edges        []ServiceEdge    `json:"edges"`
	Derivations  []DerivationEdge `json:"derivations"`
	UnknownCount int              `json:"unknown_count"`
}

// ServiceImpact describes how rotating one secret affects one service.
type ServiceImpact struct {
	Service  string    `json:"service"`
	Relation UsageKind `json:"relation,omitempty"`
	Status   string    `json:"status"`
	Path     []string  `json:"path,omitempty"`
	Reasons  []string  `json:"reasons,omitempty"`
}

// ImpactReport is the rotation blast-radius report for one secret.
type ImpactReport struct {
	Secret               string          `json:"secret"`
	GeneratedAt          string          `json:"generated_at"`
	KnownAffected        []ServiceImpact `json:"known_affected"`
	UnknownAffected      []ServiceImpact `json:"unknown_affected"`
	UnknownServices      []ServiceImpact `json:"unknown_services"`
	DerivedSecrets       []string        `json:"derived_secrets"`
	RequiresManualReview bool            `json:"requires_manual_review"`
	TotalServices        int             `json:"total_services"`
}
