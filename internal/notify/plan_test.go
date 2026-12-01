package notify

import (
	"testing"
	"time"
)

func TestBuildPlanEndsAtDeadlineAndStaysInHorizon(t *testing.T) {
	expires := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	lead := 24 * time.Hour

	plan := BuildPlan(expires, lead, SeverityHigh)
	if len(plan) == 0 {
		t.Fatal("expected reminder points")
	}

	deadline := RotationDeadline(expires, lead)
	last := plan[len(plan)-1]
	if !last.At.Equal(deadline) || last.Kind != KindDeadline {
		t.Fatalf("last point = %v (%s), want deadline %v", last.At, last.Kind, deadline)
	}

	cfg := Tier(SeverityHigh)
	earliest := plan[0].At
	if earliest.Before(deadline.Add(-cfg.Horizon)) {
		t.Fatalf("earliest reminder %v exceeds horizon %v", earliest, deadline.Add(-cfg.Horizon))
	}

	for i := 1; i < len(plan); i++ {
		gap := plan[i].At.Sub(plan[i-1].At)
		if gap != cfg.Period {
			t.Fatalf("gap at %d = %v, want %v", i, gap, cfg.Period)
		}
		if !plan[i].At.After(plan[i-1].At) {
			t.Fatal("plan must be chronological")
		}
	}
}

func TestClampSilenceNeverExceedsOnePeriod(t *testing.T) {
	cfg := Tier(SeverityCritical)

	// A request larger than one period is truncated to the cap.
	granted := ClampSilence(10*cfg.Period, SeverityCritical)
	if granted != cfg.Period {
		t.Fatalf("granted = %v, want cap %v", granted, cfg.Period)
	}

	// A smaller request is honored as-is.
	small := cfg.Period / 2
	if got := ClampSilence(small, SeverityCritical); got != small {
		t.Fatalf("granted = %v, want %v", got, small)
	}

	// Zero/negative falls back to the full one-period cap.
	if got := ClampSilence(0, SeverityCritical); got != cfg.Period {
		t.Fatalf("granted = %v, want cap %v", got, cfg.Period)
	}
}

func TestSeverityTiersOrderedByCadence(t *testing.T) {
	if Tier(SeverityCritical).Period >= Tier(SeverityHigh).Period {
		t.Fatal("critical keys must be reminded at least as often as high")
	}
	if Tier(SeverityHigh).Period >= Tier(SeverityStandard).Period {
		t.Fatal("high keys must be reminded more often than standard")
	}
	if Tier(SeverityStandard).Period >= Tier(SeverityLow).Period {
		t.Fatal("standard keys must be reminded more often than low")
	}
}

func TestNextOverdueAtUsesOverdueCadence(t *testing.T) {
	deadline := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	now := deadline.Add(7 * time.Hour)

	next := NextOverdueAt(deadline, now, SeverityCritical)
	want := deadline.Add(12 * time.Hour) // 6h overdue cadence, second cycle
	if !next.Equal(want) {
		t.Fatalf("next overdue = %v, want %v", next, want)
	}

	if got := NextOverdueAt(deadline, deadline.Add(-time.Hour), SeverityCritical); !got.IsZero() {
		t.Fatalf("expected zero time before deadline, got %v", got)
	}
}
