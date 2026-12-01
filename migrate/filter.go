package migrate

import (
	"fmt"
	"regexp"
	"strings"
)

// buildConditions turns the legacy filter tree into one flat platform
// condition list. Flattening is only safe when every junction in the tree
// combines with the same logic; a mixed and/or tree cannot be represented by
// the platform's single match mode and is returned for manual migration.
func buildConditions(legacy LegacyRule) (string, []Condition, *ManualItem) {
	root, hasRoot := legacy.filterRoot()
	if !hasRoot {
		return "", nil, manualItem(legacy, CodeEmptyFilter, "rule has no filter conditions", "")
	}

	mode, item := resolveMode(root, legacy)
	if item != nil {
		return "", nil, item
	}

	leaves := make([]LegacyFilter, 0)
	if item := collectLeaves(root, &leaves); item != nil {
		return "", nil, item
	}
	if len(leaves) == 0 {
		return "", nil, manualItem(legacy, CodeEmptyFilter, "filter tree contains no leaf conditions", "")
	}

	conditions := make([]Condition, 0, len(leaves))
	for _, leaf := range leaves {
		condition, item := convertLeaf(leaf, legacy)
		if item != nil {
			return "", nil, item
		}
		conditions = append(conditions, condition)
	}
	return mode, conditions, nil
}

// filterRoot normalizes the two legacy spellings: an inline "filter" tree or
// a top-level "filters" list combined by "logic".
func (rule LegacyRule) filterRoot() (LegacyFilter, bool) {
	if rule.Filter != nil {
		return *rule.Filter, true
	}
	if len(rule.Filters) > 0 {
		return LegacyFilter{Logic: rule.Logic, Filters: rule.Filters}, true
	}
	return LegacyFilter{}, false
}

// resolveMode determines the single platform match mode for the whole tree.
// An empty junction defaults to "all", matching the platform's own default.
// Legacy junctions spell the modes "and"/"or"; they normalize to the platform
// names "all"/"any".
func resolveMode(root LegacyFilter, legacy LegacyRule) (string, *ManualItem) {
	mode := ""
	var walk func(node LegacyFilter) *ManualItem
	walk = func(node LegacyFilter) *ManualItem {
		if len(node.Filters) == 0 {
			return nil
		}

		nodeMode, ok := canonicalLogic(node.Logic)
		if !ok {
			return manualItem(legacy, CodeUnsupportedLogic,
				"unsupported combination logic: "+node.Logic,
				"only all/any junctions are supported")
		}
		if mode == "" {
			mode = nodeMode
		} else if mode != nodeMode {
			return manualItem(legacy, CodeMixedLogic,
				"filter tree mixes all and any junctions",
				"the platform supports one match mode per rule")
		}

		for _, child := range node.Filters {
			if item := walk(child); item != nil {
				return item
			}
		}
		return nil
	}

	if item := walk(root); item != nil {
		return "", item
	}
	if mode == "" {
		mode = "all"
	}
	return mode, nil
}

// logicAliases maps legacy junction words to platform match modes.
var logicAliases = map[string]string{
	"all": "all",
	"and": "all",
	"&&":  "all",
	"any": "any",
	"or":  "any",
	"||":  "any",
}

func canonicalLogic(logic string) (string, bool) {
	name, ok := logicAliases[strings.ToLower(strings.TrimSpace(logic))]
	if !ok && strings.TrimSpace(logic) == "" {
		return "all", true
	}
	return name, ok
}

// collectLeaves walks the tree in document order, preserving the authored
// condition order so output stays deterministic.
func collectLeaves(node LegacyFilter, leaves *[]LegacyFilter) *ManualItem {
	if len(node.Filters) == 0 {
		*leaves = append(*leaves, node)
		return nil
	}
	for _, child := range node.Filters {
		if item := collectLeaves(child, leaves); item != nil {
			return item
		}
	}
	return nil
}

func convertLeaf(leaf LegacyFilter, legacy LegacyRule) (Condition, *ManualItem) {
	field := strings.TrimSpace(leaf.Field)
	if field == "" {
		return Condition{}, manualItem(legacy, CodeEmptyField,
			"condition is missing a field name", describeLeaf(leaf))
	}

	operator, ok := canonicalOperator(leaf.Operator)
	if !ok {
		return Condition{}, manualItem(legacy, CodeUnknownOperator,
			"unsupported legacy operator: "+leaf.Operator, describeLeaf(leaf))
	}
	if !supportedOperators[operator] {
		return Condition{}, manualItem(legacy, CodeUnknownOperator,
			"operator has no platform equivalent: "+operator, describeLeaf(leaf))
	}

	value := leaf.Value
	if operator == "exists" {
		if strings.TrimSpace(value) != "" {
			return Condition{}, manualItem(legacy, CodeExistsWithValue,
				"exists conditions must not carry a value", describeLeaf(leaf))
		}
		value = ""
	}

	if operator == "regexp" {
		if _, err := regexp.Compile(value); err != nil {
			return Condition{}, manualItem(legacy, CodeInvalidRegexp,
				"regular expression does not compile: "+err.Error(), describeLeaf(leaf))
		}
	}

	return Condition{Field: field, Operator: operator, Value: value}, nil
}

func describeLeaf(leaf LegacyFilter) string {
	if leaf.Field == "" && leaf.Operator == "" {
		return "empty condition node"
	}
	return fmt.Sprintf("field=%q operator=%q value=%q", leaf.Field, leaf.Operator, leaf.Value)
}

func manualItem(legacy LegacyRule, code, reason, detail string) *ManualItem {
	return &ManualItem{
		RuleID: strings.TrimSpace(legacy.ID),
		Name:   strings.TrimSpace(legacy.Name),
		Code:   code,
		Reason: reason,
		Detail: detail,
	}
}
