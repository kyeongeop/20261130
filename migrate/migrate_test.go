package migrate

import (
	"os"
	"path/filepath"
	"testing"
)

func ptrBool(value bool) *bool { return &value }
func ptrInt(value int) *int    { return &value }

func TestMigrateFlattensCommonFieldsAndAliases(t *testing.T) {
	rules := []LegacyRule{
		{
			ID:       "credential-leak",
			Name:     "外发凭据泄露",
			Severity: "high",
			Logic:    "all",
			Filters: []LegacyFilter{
				{Field: "source", Operator: "eq", Value: "external"},
				{Field: "content", Operator: "regex", Value: `\d+`},
				{Field: "department", Operator: "starts_with", Value: "fin"},
				{Field: "ticket_tag", Operator: "includes", Value: "P1"},
				{Field: "channel", Operator: "present"},
			},
		},
	}

	report := Migrate(rules)
	if report.Summary.Manual != 0 {
		t.Fatalf("expected no manual items, got %d: %+v", report.Summary.Manual, report.Manual)
	}
	if report.Summary.Migrated != 1 {
		t.Fatalf("expected 1 migrated rule, got %d", report.Summary.Migrated)
	}

	rule := report.Migrated[0]
	if rule.ID != "credential-leak" || rule.Match != "all" {
		t.Fatalf("unexpected rule identity/match: %+v", rule)
	}
	if rule.Priority != 80 {
		t.Fatalf("high severity should map to priority 80, got %d", rule.Priority)
	}
	if rule.Version != defaultVersion {
		t.Fatalf("missing version should default to %s, got %s", defaultVersion, rule.Version)
	}

	wantOperators := []string{"equals", "regexp", "prefix", "contains", "exists"}
	if len(rule.Conditions) != len(wantOperators) {
		t.Fatalf("expected %d conditions, got %d", len(wantOperators), len(rule.Conditions))
	}
	for index, want := range wantOperators {
		if rule.Conditions[index].Operator != want {
			t.Fatalf("condition %d: want operator %s, got %s", index, want, rule.Conditions[index].Operator)
		}
	}
	if last := rule.Conditions[4]; last.Operator != "exists" || last.Value != "" {
		t.Fatalf("exists condition must drop its value, got %+v", last)
	}
}

func TestMigrateAnyLogicAndNestedSameJunction(t *testing.T) {
	rules := []LegacyRule{
		{
			ID:       "internal-note",
			Priority: ptrInt(30),
			Filter: &LegacyFilter{
				Logic: "or",
				Filters: []LegacyFilter{
					{Field: "note", Operator: "contains", Value: "loan"},
					{Field: "source", Operator: "exists"},
				},
			},
		},
		{
			ID:       "nested-and",
			Severity: "medium",
			Filter: &LegacyFilter{
				Logic: "and",
				Filters: []LegacyFilter{
					{
						Logic: "and",
						Filters: []LegacyFilter{
							{Field: "region", Operator: "equals", Value: "apac"},
							{Field: "amount", Operator: "suffix", Value: "00"},
						},
					},
					{Field: "channel", Operator: "exists"},
				},
			},
		},
	}

	report := Migrate(rules)
	if report.Summary.Manual != 0 {
		t.Fatalf("unexpected manual items: %+v", report.Manual)
	}

	anyRule := report.Migrated[0]
	if anyRule.Match != "any" || len(anyRule.Conditions) != 2 {
		t.Fatalf("or junction should become match=any with 2 flat conditions: %+v", anyRule)
	}

	allRule := report.Migrated[1]
	if allRule.Match != "all" {
		t.Fatalf("and junctions should become match=all, got %s", allRule.Match)
	}
	if len(allRule.Conditions) != 3 {
		t.Fatalf("nested and tree should flatten to 3 conditions, got %d", len(allRule.Conditions))
	}
	if allRule.Priority != 50 {
		t.Fatalf("medium severity should map to priority 50, got %d", allRule.Priority)
	}
	order := []string{"region", "amount", "channel"}
	for index, field := range order {
		if allRule.Conditions[index].Field != field {
			t.Fatalf("condition order not preserved at %d: got %s", index, allRule.Conditions[index].Field)
		}
	}
}

func TestMigrateCollectsManualItems(t *testing.T) {
	rules := []LegacyRule{
		{ID: "mixed", Severity: "low", Filter: &LegacyFilter{
			Logic: "and",
			Filters: []LegacyFilter{
				{Field: "a", Operator: "equals", Value: "1"},
				{Logic: "or", Filters: []LegacyFilter{
					{Field: "b", Operator: "equals", Value: "2"},
				}},
			},
		}},
		{ID: "bad-op", Severity: "low", Filter: &LegacyFilter{
			Logic:   "all",
			Filters: []LegacyFilter{{Field: "score", Operator: "gt", Value: "90"}},
		}},
		{ID: "negated", Severity: "info", Filter: &LegacyFilter{
			Logic:   "all",
			Filters: []LegacyFilter{{Field: "env", Operator: "ne", Value: "prod"}},
		}},
		{ID: "bad-regexp", Severity: "info", Filter: &LegacyFilter{
			Logic:   "all",
			Filters: []LegacyFilter{{Field: "content", Operator: "regexp", Value: "([0-9]+"}},
		}},
		{ID: "no-priority", Filter: &LegacyFilter{
			Logic:   "all",
			Filters: []LegacyFilter{{Field: "x", Operator: "equals", Value: "y"}},
		}},
		{ID: "disabled", Enabled: ptrBool(false), Severity: "high", Filter: &LegacyFilter{
			Logic:   "all",
			Filters: []LegacyFilter{{Field: "x", Operator: "equals", Value: "y"}},
		}},
		{Severity: "low", Filter: &LegacyFilter{
			Logic:   "all",
			Filters: []LegacyFilter{{Field: "x", Operator: "equals", Value: "y"}},
		}},
		{ID: "empty", Severity: "low"},
	}

	report := Migrate(rules)
	if report.Summary.Migrated != 0 {
		t.Fatalf("expected no migrated rules, got %d", report.Summary.Migrated)
	}
	if report.Summary.Manual != len(rules) {
		t.Fatalf("expected %d manual items, got %d", len(rules), report.Summary.Manual)
	}

	codes := map[string]string{}
	for _, item := range report.Manual {
		codes[item.RuleID] = item.Code
		if item.Reason == "" {
			t.Fatalf("manual item for %s is missing a reason", item.RuleID)
		}
	}
	wantCodes := map[string]string{
		"mixed":       CodeMixedLogic,
		"bad-op":      CodeUnknownOperator,
		"negated":     CodeUnknownOperator,
		"bad-regexp":  CodeInvalidRegexp,
		"no-priority": CodeBadPriority,
		"disabled":    CodeDisabledRule,
		"":            CodeMissingID,
		"empty":       CodeEmptyFilter,
	}
	for id, want := range wantCodes {
		if codes[id] != want {
			t.Fatalf("rule %q: want code %s, got %s", id, want, codes[id])
		}
	}
}

func TestMigrateIsDeterministic(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "testdata", "legacy_rules.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	rules, err := DecodeLegacyRules(data)
	if err != nil {
		t.Fatalf("decode fixture: %v", err)
	}

	first := Migrate(rules)
	second := Migrate(rules)

	firstJSON, err := EncodeReport(first)
	if err != nil {
		t.Fatalf("encode first report: %v", err)
	}
	secondJSON, err := EncodeReport(second)
	if err != nil {
		t.Fatalf("encode second report: %v", err)
	}
	if string(firstJSON) != string(secondJSON) {
		t.Fatal("repeated migration produced different output")
	}

	if first.Summary.Total != len(rules) {
		t.Fatalf("summary total = %d, want %d", first.Summary.Total, len(rules))
	}
	if first.Summary.Migrated+first.Summary.Manual != first.Summary.Total {
		t.Fatal("summary counts do not add up")
	}
}

func TestMigrateFileFixture(t *testing.T) {
	report, err := MigrateFile(filepath.Join("..", "testdata", "legacy_rules.json"))
	if err != nil {
		t.Fatalf("migrate fixture: %v", err)
	}
	if report.Summary.Migrated != 3 {
		t.Fatalf("expected 3 migrated rules, got %d", report.Summary.Migrated)
	}
	if report.Summary.Manual != 7 {
		t.Fatalf("expected 7 manual items, got %d", report.Summary.Manual)
	}

	ids := map[string]bool{}
	for _, rule := range report.Migrated {
		ids[rule.ID] = true
		if len(rule.Conditions) == 0 {
			t.Fatalf("migrated rule %s has no conditions", rule.ID)
		}
	}
	for _, want := range []string{"credential-leak", "internal-note", "nested-and"} {
		if !ids[want] {
			t.Fatalf("expected migrated rule %s", want)
		}
	}
}
