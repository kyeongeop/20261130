package redaction

import (
	"encoding/json"
	"os"
)

// Rule describes one local redaction rule. Source is reported with every match
// so an evaluation result can be traced back to the rule that caused it.
type Rule struct {
	ID          string   `json:"id"`
	Source      string   `json:"source"`
	Kind        string   `json:"kind"`
	Keys        []string `json:"keys,omitempty"`
	Replacement string   `json:"replacement,omitempty"`
	SkipValues  []string `json:"skip_values,omitempty"`
	TakeRest    bool     `json:"take_rest,omitempty"`
}

// RuleSet is the versioned rule input evaluated by the command.
type RuleSet struct {
	Version     string `json:"version"`
	Description string `json:"description,omitempty"`
	Rules       []Rule `json:"rules"`
}

// LoadRuleSet reads and validates a JSON rule file from the repository.
func LoadRuleSet(path string) (RuleSet, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return RuleSet{}, err
	}

	var set RuleSet
	if err := json.Unmarshal(data, &set); err != nil {
		return RuleSet{}, err
	}
	if err := set.Validate(); err != nil {
		return RuleSet{}, err
	}
	return set, nil
}

// Validate rejects ambiguous rule sets before an evaluation is recorded.
func (set RuleSet) Validate() error {
	if set.Version == "" {
		return ruleError("rule version is required")
	}
	if len(set.Rules) == 0 {
		return ruleError("at least one rule is required")
	}

	seen := make(map[string]bool, len(set.Rules))
	for _, rule := range set.Rules {
		if rule.ID == "" {
			return ruleError("rule id is required")
		}
		if seen[rule.ID] {
			return ruleError("duplicate rule id: " + rule.ID)
		}
		seen[rule.ID] = true
		if rule.Source == "" {
			return ruleError("rule source is required: " + rule.ID)
		}
		if rule.Kind != "key" {
			return ruleError("unsupported rule kind for " + rule.ID + ": " + rule.Kind)
		}
		if len(rule.Keys) == 0 {
			return ruleError("rule keys are required: " + rule.ID)
		}
		for _, key := range rule.Keys {
			if key == "" {
				return ruleError("rule key is empty: " + rule.ID)
			}
		}
		if rule.Replacement == "" {
			return ruleError("replacement is required: " + rule.ID)
		}
	}
	return nil
}

type ruleError string

func (e ruleError) Error() string {
	return string(e)
}
