package rules

import "time"

// Config is the on-disk rule package. All rule data stays in repository JSON
// files; the engine never talks to a remote service.
type Config struct {
	Packages     []Package     `json:"packages"`
	Rules        []Rule        `json:"rules"`
	Suppressions []Suppression `json:"suppressions,omitempty"`
	Exceptions   []Exception   `json:"exceptions,omitempty"`
}

// Package supplies defaults for every rule that belongs to it.
type Package struct {
	ID              string `json:"id"`
	Name            string `json:"name,omitempty"`
	DefaultPriority int    `json:"default_priority"`
}

// Rule is a detection rule. Priority nil means "use the package default";
// a non-nil value is a per-rule override.
type Rule struct {
	ID          string   `json:"id"`
	PackageID   string   `json:"package_id"`
	Name        string   `json:"name,omitempty"`
	Description string   `json:"description,omitempty"`
	Field       string   `json:"field,omitempty"`
	Pattern     string   `json:"pattern"`
	Priority    *int     `json:"priority,omitempty"`
	Suppresses  []string `json:"suppresses,omitempty"`
	Enabled     *bool    `json:"enabled,omitempty"`
}

// Suppression removes a target rule from the alert set while the source rule
// also matches. ExpiresAt makes a suppression temporary; a zero value means it
// never expires.
type Suppression struct {
	ID           string     `json:"id,omitempty"`
	SourceRuleID string     `json:"source_rule_id"`
	TargetRuleID string     `json:"target_rule_id"`
	Reason       string     `json:"reason,omitempty"`
	StartsAt     *time.Time `json:"starts_at,omitempty"`
	ExpiresAt    *time.Time `json:"expires_at,omitempty"`
}

// Exception is a time-boxed override. An exception can temporarily disable a
// suppression, override the effective priority of one rule, or do both.
type Exception struct {
	ID            string     `json:"id"`
	RuleID        string     `json:"rule_id,omitempty"`
	SuppressionID string     `json:"suppression_id,omitempty"`
	SourceRuleID  string     `json:"source_rule_id,omitempty"`
	TargetRuleID  string     `json:"target_rule_id,omitempty"`
	Reason        string     `json:"reason,omitempty"`
	Priority      *int       `json:"priority,omitempty"`
	StartsAt      *time.Time `json:"starts_at,omitempty"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
}

// Event is the input to conflict resolution. Fields holds the values that rule
// patterns are matched against.
type Event struct {
	ID        string         `json:"id"`
	Timestamp *time.Time     `json:"timestamp,omitempty"`
	Fields    map[string]any `json:"fields,omitempty"`
}

type EventFile struct {
	Events []Event `json:"events"`
}

// PrioritySource records where the final priority came from.
type PrioritySource string

const (
	PriorityPackageDefault PrioritySource = "package_default"
	PriorityRuleOverride   PrioritySource = "rule_override"
	PriorityException      PrioritySource = "exception_override"
)

type AppliedException struct {
	ID     string `json:"id"`
	RuleID string `json:"rule_id,omitempty"`
	Action string `json:"action"`
	Reason string `json:"reason,omitempty"`
}

// RuleHit is one rule that matched an event, after effective-priority
// resolution.
type RuleHit struct {
	RuleID       string         `json:"rule_id"`
	PackageID    string         `json:"package_id"`
	Name         string         `json:"name,omitempty"`
	Priority     int            `json:"priority"`
	PriorityFrom PrioritySource `json:"priority_source"`
}

type SuppressedRule struct {
	RuleHit
	Reason       string   `json:"reason"`
	SuppressedBy []string `json:"suppressed_by,omitempty"`
}

// Resolution is the conflict view for one event: the single rule that should
// alert and every overlapping rule that was suppressed.
type Resolution struct {
	EventID       string             `json:"event_id,omitempty"`
	EvaluatedAt   time.Time          `json:"evaluated_at"`
	MatchedRules  []RuleHit          `json:"matched_rules"`
	PrimaryRule   *RuleHit           `json:"primary_rule"`
	Suppressed    []SuppressedRule   `json:"suppressed_rules"`
	HasConflict   bool               `json:"has_conflict"`
	Exceptions    []AppliedException `json:"applied_exceptions,omitempty"`
	CycleDetected bool               `json:"cycle_detected,omitempty"`
}
