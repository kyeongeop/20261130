package migrate

// LegacyRule is one rule in the retired detection format. A rule matches when
// its top-level filter tree evaluates to true.
//
// The legacy format lets authors nest and/or filters freely. The new platform
// only supports one flat combination mode per rule, so nested trees are
// flattened when every junction shares the same mode; mixed trees are reported
// for manual migration.
type LegacyRule struct {
	ID          string         `json:"id"`
	Name        string         `json:"name,omitempty"`
	Description string         `json:"description,omitempty"`
	Enabled     *bool          `json:"enabled,omitempty"`
	Severity    string         `json:"severity,omitempty"`
	Priority    *int           `json:"priority,omitempty"`
	Filter      *LegacyFilter  `json:"filter,omitempty"`
	Filters     []LegacyFilter `json:"filters,omitempty"`
	Logic       string         `json:"logic,omitempty"`
	Version     string         `json:"version,omitempty"`
}

// LegacyFilter is one node of the legacy condition tree. Leaf nodes carry a
// field comparison; group nodes carry nested filters joined by Logic.
type LegacyFilter struct {
	Field    string         `json:"field,omitempty"`
	Operator string         `json:"operator,omitempty"`
	Value    string         `json:"value,omitempty"`
	Logic    string         `json:"logic,omitempty"`
	Filters  []LegacyFilter `json:"filters,omitempty"`
}

// Rule is the new platform rule. It mirrors the versioned rule document used
// across the orchestration platform: one flat condition list with a single
// match mode and a numeric priority.
type Rule struct {
	ID         string      `json:"id"`
	Version    string      `json:"version"`
	Name       string      `json:"name,omitempty"`
	Priority   int         `json:"priority"`
	Match      string      `json:"match,omitempty"`
	Conditions []Condition `json:"conditions"`
}

// Condition is one field comparison on the new platform.
type Condition struct {
	Field    string `json:"field"`
	Operator string `json:"operator"`
	Value    string `json:"value,omitempty"`
}

// ManualItem describes a legacy rule that could not be converted
// automatically. Operators work through this list instead of guessing.
type ManualItem struct {
	RuleID string `json:"rule_id"`
	Name   string `json:"name,omitempty"`
	Reason string `json:"reason"`
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"`
}

// Report is the deterministic result of migrating one legacy rule set.
type Report struct {
	Migrated []Rule       `json:"migrated"`
	Manual   []ManualItem `json:"manual"`
	Summary  Summary      `json:"summary"`
}

// Summary counts the migration outcome for quick verification and reporting.
type Summary struct {
	Total    int `json:"total"`
	Migrated int `json:"migrated"`
	Manual   int `json:"manual"`
}
