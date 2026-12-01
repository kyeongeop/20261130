package evaluation

import "logredaction/internal/redaction"

const (
	OutcomeHit             = "hit"
	OutcomeMissedRedaction = "missed_redaction"
	OutcomeFalseRedaction  = "false_redaction"
	OutcomeRetained        = "retained"
)

type CaseResult struct {
	ID                    string   `json:"id"`
	Category              string   `json:"category"`
	Description           string   `json:"description,omitempty"`
	Outcome               string   `json:"outcome"`
	Input                 string   `json:"input"`
	Output                string   `json:"output"`
	Changed               bool     `json:"changed"`
	RuleIDs               []string `json:"rule_ids"`
	RuleSources           []string `json:"rule_sources"`
	ExpectedRuleIDs       []string `json:"expected_rule_ids"`
	ExpectedRuleSources   []string `json:"expected_rule_sources"`
	MissingRuleIDs        []string `json:"missing_rule_ids"`
	MissingRuleSources    []string `json:"missing_rule_sources"`
	UnexpectedRuleIDs     []string `json:"unexpected_rule_ids"`
	UnexpectedRuleSources []string `json:"unexpected_rule_sources"`
}

type Tally struct {
	Total            int `json:"total"`
	Hits             int `json:"hits"`
	MissedRedactions int `json:"missed_redactions"`
	FalseRedactions  int `json:"false_redactions"`
	Retained         int `json:"retained"`
}

type Summary struct {
	Total            int              `json:"total"`
	Hits             int              `json:"hits"`
	MissedRedactions int              `json:"missed_redactions"`
	FalseRedactions  int              `json:"false_redactions"`
	Retained         int              `json:"retained"`
	Failed           int              `json:"failed"`
	ByCategory       map[string]Tally `json:"by_category"`
}

type Report struct {
	SchemaVersion  string       `json:"schema_version"`
	RuleVersion    string       `json:"rule_version"`
	RuleDigest     string       `json:"rule_digest"`
	CaseSetVersion string       `json:"case_set_version"`
	CaseSetDigest  string       `json:"case_set_digest"`
	HistoryRun     int          `json:"history_run,omitempty"`
	Summary        Summary      `json:"summary"`
	Cases          []CaseResult `json:"cases"`
}

// Evaluate runs all case categories against one rule set version.
func Evaluate(rules redaction.RuleSet, cases CaseSet) Report {
	report := Report{
		SchemaVersion:  "1",
		RuleVersion:    rules.Version,
		RuleDigest:     Digest(rules),
		CaseSetVersion: cases.Version,
		CaseSetDigest:  Digest(cases),
		Summary: Summary{
			ByCategory: map[string]Tally{
				CategoryNeedsRedaction: {},
				CategoryKeep:           {},
				CategoryBoundary:       {},
			},
		},
		Cases: make([]CaseResult, 0, len(cases.Cases)),
	}

	ruleSources := make(map[string]string, len(rules.Rules))
	for _, rule := range rules.Rules {
		ruleSources[rule.ID] = rule.Source
	}

	for _, item := range cases.Cases {
		redacted := rules.Redact(item.Input)
		actualIDs, actualSources := uniqueMatches(redacted.Matches)
		expectedSources := sourcesFor(item.Expect.RuleIDs, ruleSources)
		missingIDs, missingSources := difference(item.Expect.RuleIDs, actualIDs, ruleSources)
		unexpectedIDs, unexpectedSources := difference(actualIDs, item.Expect.RuleIDs, ruleSources)
		changed := redacted.Output != item.Input

		result := CaseResult{
			ID:                    item.ID,
			Category:              item.Category,
			Description:           item.Description,
			Input:                 item.Input,
			Output:                redacted.Output,
			Changed:               changed,
			RuleIDs:               actualIDs,
			RuleSources:           actualSources,
			ExpectedRuleIDs:       append([]string{}, item.Expect.RuleIDs...),
			ExpectedRuleSources:   expectedSources,
			MissingRuleIDs:        missingIDs,
			MissingRuleSources:    missingSources,
			UnexpectedRuleIDs:     unexpectedIDs,
			UnexpectedRuleSources: unexpectedSources,
		}

		if item.Expect.Redacted {
			switch {
			case !changed || len(missingIDs) > 0:
				result.Outcome = OutcomeMissedRedaction
			case len(unexpectedIDs) > 0:
				result.Outcome = OutcomeFalseRedaction
			case item.Expect.Output != "" && redacted.Output != item.Expect.Output:
				result.Outcome = OutcomeMissedRedaction
			default:
				result.Outcome = OutcomeHit
			}
		} else if changed {
			result.Outcome = OutcomeFalseRedaction
		} else {
			result.Outcome = OutcomeRetained
		}

		report.Cases = append(report.Cases, result)
		addToSummary(&report.Summary, result)
	}
	return report
}

func addToSummary(summary *Summary, result CaseResult) {
	tally := summary.ByCategory[result.Category]
	summary.Total++
	tally.Total++

	switch result.Outcome {
	case OutcomeHit:
		summary.Hits++
		tally.Hits++
	case OutcomeMissedRedaction:
		summary.MissedRedactions++
		tally.MissedRedactions++
	case OutcomeFalseRedaction:
		summary.FalseRedactions++
		tally.FalseRedactions++
	case OutcomeRetained:
		summary.Retained++
		tally.Retained++
	}
	summary.ByCategory[result.Category] = tally
	summary.Failed = summary.MissedRedactions + summary.FalseRedactions
}

func uniqueMatches(matches []redaction.Match) ([]string, []string) {
	ids := make([]string, 0, len(matches))
	sources := make([]string, 0, len(matches))
	seenIDs := make(map[string]bool, len(matches))
	seenSources := make(map[string]bool, len(matches))

	for _, match := range matches {
		if !seenIDs[match.RuleID] {
			seenIDs[match.RuleID] = true
			ids = append(ids, match.RuleID)
		}
		if !seenSources[match.Source] {
			seenSources[match.Source] = true
			sources = append(sources, match.Source)
		}
	}
	return ids, sources
}

func sourcesFor(ids []string, ruleSources map[string]string) []string {
	sources := make([]string, 0, len(ids))
	for _, id := range ids {
		if source, ok := ruleSources[id]; ok {
			sources = append(sources, source)
		}
	}
	return sources
}

func difference(ids, other []string, ruleSources map[string]string) ([]string, []string) {
	otherSet := make(map[string]bool, len(other))
	for _, id := range other {
		otherSet[id] = true
	}

	missing := make([]string, 0)
	sources := make([]string, 0)
	for _, id := range ids {
		if !otherSet[id] {
			missing = append(missing, id)
			sources = append(sources, ruleSources[id])
		}
	}
	return missing, sources
}
