package migrate

import "strings"

// operatorAliases maps legacy operator spellings, including historical
// aliases, to the canonical operator names understood by the new platform.
var operatorAliases = map[string]string{
	"eq":          "equals",
	"equals":      "equals",
	"equal":       "equals",
	"==":          "equals",
	"ne":          "not_equals",
	"neq":         "not_equals",
	"not_equals":  "not_equals",
	"!=":          "not_equals",
	"contains":    "contains",
	"includes":    "contains",
	"has":         "contains",
	"prefix":      "prefix",
	"starts_with": "prefix",
	"startswith":  "prefix",
	"begins_with": "prefix",
	"suffix":      "suffix",
	"ends_with":   "suffix",
	"endswith":    "suffix",
	"regexp":      "regexp",
	"regex":       "regexp",
	"matches":     "regexp",
	"exists":      "exists",
	"present":     "exists",
	"not_exists":  "not_exists",
	"absent":      "not_exists",
}

// supportedOperators are the operators the new platform can evaluate. Any
// legacy operator outside this set forces a manual migration entry.
var supportedOperators = map[string]bool{
	"equals":   true,
	"contains": true,
	"prefix":   true,
	"suffix":   true,
	"regexp":   true,
	"exists":   true,
}

// severityPriority maps legacy severity words to numeric platform priorities.
var severityPriority = map[string]int{
	"critical": 100,
	"high":     80,
	"medium":   50,
	"low":      20,
	"info":     10,
}

// canonicalOperator resolves a legacy operator to its platform name.
// The second return value is false when no known alias matches.
func canonicalOperator(legacy string) (string, bool) {
	name, ok := operatorAliases[strings.ToLower(strings.TrimSpace(legacy))]
	return name, ok
}

// severityToPriority resolves a legacy severity word to a priority value.
func severityToPriority(severity string) (int, bool) {
	priority, ok := severityPriority[strings.ToLower(strings.TrimSpace(severity))]
	return priority, ok
}
