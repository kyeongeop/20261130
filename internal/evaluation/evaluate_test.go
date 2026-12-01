package evaluation

import (
	"testing"

	"logredaction/internal/redaction"
)

func evaluationRules() redaction.RuleSet {
	return redaction.RuleSet{
		Version: "rules-v1",
		Rules: []redaction.Rule{
			{
				ID:          "phone",
				Source:      "rules.json#phone",
				Kind:        "key",
				Keys:        []string{"phone"},
				Replacement: "[REDACTED]",
				SkipValues:  []string{"unknown"},
			},
			{
				ID:          "email",
				Source:      "rules.json#email",
				Kind:        "key",
				Keys:        []string{"email"},
				Replacement: "[REDACTED]",
			},
		},
	}
}

func TestEvaluateOutcomesAndSources(t *testing.T) {
	rules := evaluationRules()
	cases := CaseSet{
		Version: "cases-v1",
		Cases: []Case{
			{
				ID:       "hit",
				Category: CategoryNeedsRedaction,
				Input:    "phone=13800138000",
				Expect: Expectation{
					Redacted: true,
					RuleIDs:  []string{"phone"},
					Output:   "phone=[REDACTED]",
				},
			},
			{
				ID:       "missed",
				Category: CategoryNeedsRedaction,
				Input:    "status=ok",
				Expect: Expectation{
					Redacted: true,
					RuleIDs:  []string{"phone"},
				},
			},
			{
				ID:       "false-positive",
				Category: CategoryKeep,
				Input:    "phone=13800138000",
				Expect: Expectation{
					Redacted: false,
				},
			},
			{
				ID:       "retained",
				Category: CategoryKeep,
				Input:    "phone_count=3",
				Expect: Expectation{
					Redacted: false,
				},
			},
			{
				ID:       "boundary-retained",
				Category: CategoryBoundary,
				Input:    "phone=unknown",
				Expect: Expectation{
					Redacted: false,
				},
			},
			{
				ID:       "unexpected-rule",
				Category: CategoryNeedsRedaction,
				Input:    "phone=13800138000 email=a@b.com",
				Expect: Expectation{
					Redacted: true,
					RuleIDs:  []string{"phone"},
				},
			},
		},
	}

	report := Evaluate(rules, cases)
	if report.Summary.Total != 6 {
		t.Fatalf("total = %d, want 6", report.Summary.Total)
	}
	if report.Summary.Hits != 1 {
		t.Fatalf("hits = %d, want 1", report.Summary.Hits)
	}
	if report.Summary.MissedRedactions != 1 {
		t.Fatalf("missed = %d, want 1", report.Summary.MissedRedactions)
	}
	if report.Summary.FalseRedactions != 2 {
		t.Fatalf("false = %d, want 2", report.Summary.FalseRedactions)
	}
	if report.Summary.Retained != 2 {
		t.Fatalf("retained = %d, want 2", report.Summary.Retained)
	}
	if report.Summary.Failed != 3 {
		t.Fatalf("failed = %d, want 3", report.Summary.Failed)
	}

	byID := make(map[string]CaseResult, len(report.Cases))
	for _, item := range report.Cases {
		byID[item.ID] = item
	}

	hit := byID["hit"]
	if hit.Outcome != OutcomeHit {
		t.Fatalf("hit outcome = %q", hit.Outcome)
	}
	if len(hit.RuleSources) != 1 || hit.RuleSources[0] != "rules.json#phone" {
		t.Fatalf("hit rule sources = %#v", hit.RuleSources)
	}

	missed := byID["missed"]
	if len(missed.MissingRuleIDs) != 1 || missed.MissingRuleIDs[0] != "phone" {
		t.Fatalf("missing rules = %#v", missed.MissingRuleIDs)
	}
	if len(missed.MissingRuleSources) != 1 || missed.MissingRuleSources[0] != "rules.json#phone" {
		t.Fatalf("missing rule sources = %#v", missed.MissingRuleSources)
	}

	unexpected := byID["unexpected-rule"]
	if unexpected.Outcome != OutcomeFalseRedaction {
		t.Fatalf("unexpected-rule outcome = %q", unexpected.Outcome)
	}
	if len(unexpected.UnexpectedRuleIDs) != 1 || unexpected.UnexpectedRuleIDs[0] != "email" {
		t.Fatalf("unexpected rules = %#v", unexpected.UnexpectedRuleIDs)
	}

	if report.RuleVersion != "rules-v1" || report.CaseSetVersion != "cases-v1" {
		t.Fatalf("versions = %q %q", report.RuleVersion, report.CaseSetVersion)
	}
	if report.RuleDigest == "" || report.CaseSetDigest == "" {
		t.Fatal("report is missing content digests")
	}
}

func TestValidateAgainstRulesRejectsUnknownRule(t *testing.T) {
	cases := CaseSet{
		Version: "v1",
		Cases: []Case{
			{
				ID:       "stale",
				Category: CategoryNeedsRedaction,
				Input:    "phone=1",
				Expect: Expectation{
					Redacted: true,
					RuleIDs:  []string{"missing"},
				},
			},
		},
	}

	if err := cases.ValidateAgainstRules(evaluationRules()); err == nil {
		t.Fatal("unknown expected rule accepted")
	}
}

func TestCaseSetValidateRequiresAllCategories(t *testing.T) {
	cases := CaseSet{
		Version: "v1",
		Cases: []Case{
			{
				ID:       "hit",
				Category: CategoryNeedsRedaction,
				Input:    "phone=1",
				Expect: Expectation{
					Redacted: true,
					RuleIDs:  []string{"phone"},
				},
			},
			{
				ID:       "keep",
				Category: CategoryKeep,
				Input:    "status=ok",
				Expect:   Expectation{Redacted: false},
			},
		},
	}

	if err := cases.Validate(); err == nil {
		t.Fatal("case set without boundary cases accepted")
	}
}

func TestRepositoryCaseSetPasses(t *testing.T) {
	rules, err := redaction.LoadRuleSet("../../testdata/rules/rules.json")
	if err != nil {
		t.Fatalf("load rules: %v", err)
	}
	cases, err := LoadCaseSet("../../testdata/evaluation/cases.json")
	if err != nil {
		t.Fatalf("load cases: %v", err)
	}
	if err := cases.ValidateAgainstRules(rules); err != nil {
		t.Fatalf("validate case expectations: %v", err)
	}

	report := Evaluate(rules, cases)
	if report.Summary.Failed != 0 {
		t.Fatalf("repository evaluation failed: %+v", report.Summary)
	}
	if report.Summary.Total != len(cases.Cases) {
		t.Fatalf("total = %d, cases = %d", report.Summary.Total, len(cases.Cases))
	}
	for _, category := range []string{CategoryNeedsRedaction, CategoryKeep, CategoryBoundary} {
		if report.Summary.ByCategory[category].Total == 0 {
			t.Fatalf("category %s has no cases", category)
		}
	}
}
