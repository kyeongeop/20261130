package evaluation

import (
	"encoding/json"
	"os"

	"logredaction/internal/redaction"
)

const (
	CategoryNeedsRedaction = "needs_redaction"
	CategoryKeep           = "keep"
	CategoryBoundary       = "boundary"
)

// Expectation is the minimum observable behavior for one case.
type Expectation struct {
	Redacted bool     `json:"redacted"`
	RuleIDs  []string `json:"rule_ids,omitempty"`
	Output   string   `json:"output,omitempty"`
}

// Case is one local evaluation sample.
type Case struct {
	ID          string      `json:"id"`
	Category    string      `json:"category"`
	Description string      `json:"description,omitempty"`
	Input       string      `json:"input"`
	Expect      Expectation `json:"expect"`
}

// CaseSet is the versioned collection evaluated in a single run.
type CaseSet struct {
	Version     string `json:"version"`
	Description string `json:"description,omitempty"`
	Cases       []Case `json:"cases"`
}

func LoadCaseSet(path string) (CaseSet, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return CaseSet{}, err
	}

	var set CaseSet
	if err := json.Unmarshal(data, &set); err != nil {
		return CaseSet{}, err
	}
	if err := set.Validate(); err != nil {
		return CaseSet{}, err
	}
	return set, nil
}

func (set CaseSet) Validate() error {
	if set.Version == "" {
		return evaluationError("case set version is required")
	}
	if len(set.Cases) == 0 {
		return evaluationError("at least one case is required")
	}

	seen := make(map[string]bool, len(set.Cases))
	categoryCounts := map[string]int{
		CategoryNeedsRedaction: 0,
		CategoryKeep:           0,
		CategoryBoundary:       0,
	}
	for _, item := range set.Cases {
		if item.ID == "" {
			return evaluationError("case id is required")
		}
		if seen[item.ID] {
			return evaluationError("duplicate case id: " + item.ID)
		}
		seen[item.ID] = true

		switch item.Category {
		case CategoryNeedsRedaction:
			categoryCounts[item.Category]++
			if !item.Expect.Redacted {
				return evaluationError("needs_redaction case must expect redaction: " + item.ID)
			}
		case CategoryKeep:
			categoryCounts[item.Category]++
			if item.Expect.Redacted {
				return evaluationError("keep case must not expect redaction: " + item.ID)
			}
			if len(item.Expect.RuleIDs) > 0 {
				return evaluationError("keep case must not expect rules: " + item.ID)
			}
			if item.Expect.Output != "" && item.Expect.Output != item.Input {
				return evaluationError("keep case expected output must equal input: " + item.ID)
			}
		case CategoryBoundary:
			categoryCounts[item.Category]++
		default:
			return evaluationError("unsupported case category for " + item.ID + ": " + item.Category)
		}

		if item.Expect.Redacted && len(item.Expect.RuleIDs) == 0 {
			return evaluationError("redaction case must name expected rules: " + item.ID)
		}
		if !item.Expect.Redacted && len(item.Expect.RuleIDs) > 0 {
			return evaluationError("non-redaction case must not name expected rules: " + item.ID)
		}
	}
	for category, count := range categoryCounts {
		if count == 0 {
			return evaluationError("case set requires at least one " + category + " case")
		}
	}
	return nil
}

// ValidateAgainstRules ensures every expected rule belongs to the evaluated
// rule version, so a stale expectation cannot silently look like a miss.
func (set CaseSet) ValidateAgainstRules(rules redaction.RuleSet) error {
	known := make(map[string]bool, len(rules.Rules))
	for _, rule := range rules.Rules {
		known[rule.ID] = true
	}

	for _, item := range set.Cases {
		for _, ruleID := range item.Expect.RuleIDs {
			if !known[ruleID] {
				return evaluationError("case " + item.ID + " expects unknown rule: " + ruleID)
			}
		}
	}
	return nil
}

type evaluationError string

func (e evaluationError) Error() string {
	return string(e)
}
