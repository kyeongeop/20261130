// Package notify contains the expiration-reminder domain model: reminder
// plan generation, importance tiers and silence/acknowledgment rules.
package notify

import "time"

// Importance levels decide how aggressively a key is reminded.
const (
	SeverityCritical = "critical"
	SeverityHigh     = "high"
	SeverityStandard = "standard"
	SeverityLow      = "low"
)

// TierConfig describes the cadence of one importance level.
type TierConfig struct {
	Severity string
	// Period is the base reminder interval and therefore the maximum
	// silence window a single acknowledgment may grant.
	Period time.Duration
	// Horizon is how long before the rotation deadline reminders start.
	Horizon time.Duration
	// OverduePeriod is the cadence used once the key is past its deadline.
	OverduePeriod time.Duration
}

// Tiers is the single source of truth for reminder cadences. The period
// doubles as the "one cycle" silence cap for acknowledgments.
var Tiers = map[string]TierConfig{
	SeverityCritical: {Severity: SeverityCritical, Period: 12 * time.Hour, Horizon: 14 * 24 * time.Hour, OverduePeriod: 6 * time.Hour},
	SeverityHigh:     {Severity: SeverityHigh, Period: 24 * time.Hour, Horizon: 10 * 24 * time.Hour, OverduePeriod: 12 * time.Hour},
	SeverityStandard: {Severity: SeverityStandard, Period: 3 * 24 * time.Hour, Horizon: 7 * 24 * time.Hour, OverduePeriod: 24 * time.Hour},
	SeverityLow:      {Severity: SeverityLow, Period: 7 * 24 * time.Hour, Horizon: 5 * 24 * time.Hour, OverduePeriod: 3 * 24 * time.Hour},
}

// Tier returns the cadence for a severity, falling back to standard.
func Tier(severity string) TierConfig {
	if cfg, ok := Tiers[severity]; ok {
		return cfg
	}
	return Tiers[SeverityStandard]
}

// PlanPoint is one scheduled reminder in the generated plan.
type PlanPoint struct {
	At    time.Time
	Kind  string // "planned" | "deadline"
	Label string
}

const (
	KindPlanned  = "planned"
	KindDeadline = "deadline"
	KindOverdue  = "overdue"
	KindExpired  = "expired"
)

// Reminder statuses persisted by the scheduler.
const (
	StatusScheduled  = "scheduled"
	StatusDelivered  = "delivered"
	StatusSuppressed = "suppressed"
	StatusRotated    = "rotated"
)

// RotationDeadline returns the latest instant at which rotation must have
// happened: expiry minus the lead time required to perform the rotation.
func RotationDeadline(expiresAt time.Time, rotationLead time.Duration) time.Time {
	return expiresAt.Add(-rotationLead)
}

// BuildPlan generates the full reminder plan for a key from its expiry
// date, the time required for rotation and its service importance.
// Points run backwards from the rotation deadline, one tier period apart,
// never earlier than deadline minus the tier horizon.
func BuildPlan(expiresAt time.Time, rotationLead time.Duration, severity string) []PlanPoint {
	cfg := Tier(severity)
	deadline := RotationDeadline(expiresAt, rotationLead)

	points := []PlanPoint{{At: deadline.UTC(), Kind: KindDeadline, Label: "rotation deadline"}}
	for at := deadline.Add(-cfg.Period); !at.Before(deadline.Add(-cfg.Horizon)); at = at.Add(-cfg.Period) {
		points = append(points, PlanPoint{At: at.UTC(), Kind: KindPlanned, Label: "scheduled expiration reminder"})
	}

	// Points were created newest-first; return chronological order.
	for i, j := 0, len(points)-1; i < j; i, j = i+1, j-1 {
		points[i], points[j] = points[j], points[i]
	}
	return points
}

// NextOverdueAt returns the reminder time immediately following from when
// the key became overdue, using the tier's overdue cadence.
func NextOverdueAt(deadline, now time.Time, severity string) time.Time {
	cfg := Tier(severity)
	if !now.After(deadline) {
		return time.Time{}
	}
	elapsed := now.Sub(deadline)
	cycles := elapsed / cfg.OverduePeriod
	return deadline.Add((cycles + 1) * cfg.OverduePeriod).UTC()
}

// SilenceCap returns the maximum silence window one acknowledgment may
// grant: exactly one reminder period of the key's importance tier.
func SilenceCap(severity string) time.Duration {
	return Tier(severity).Period
}

// ClampSilence enforces the hard rule that an acknowledgment can never
// silence the same key for more than one reminder period. A requested
// window of zero or below falls back to the full one-period cap; any
// larger request is truncated to the cap.
func ClampSilence(requested time.Duration, severity string) time.Duration {
	capWindow := SilenceCap(severity)
	if requested <= 0 || requested > capWindow {
		return capWindow
	}
	return requested
}
