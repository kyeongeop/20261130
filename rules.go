package desensitize

import (
	"fmt"
	"regexp"
	"strings"
)

// EvaluateRule applies every matcher to data and returns the rule verdict.
func EvaluateRule(rule Rule, data any) (bool, error) {
	mode := strings.ToLower(strings.TrimSpace(rule.Mode))
	switch mode {
	case "", "and":
		mode = "all"
	case "or":
		mode = "any"
	}
	if mode != "all" && mode != "any" {
		return false, fmt.Errorf("rule %s has unknown mode %q", rule.ID, rule.Mode)
	}
	if len(rule.Matchers) == 0 {
		return mode == "all", nil
	}
	matchedAny := false
	for _, matcher := range rule.Matchers {
		matched, err := EvaluateMatcher(matcher, data)
		if err != nil {
			return false, err
		}
		if matched {
			matchedAny = true
		}
		if mode == "all" && !matched {
			return false, nil
		}
		if mode == "any" && matched {
			return true, nil
		}
	}
	if mode == "any" {
		return matchedAny, nil
	}
	return true, nil
}

// EvaluateMatcher evaluates one field matcher against data.
func EvaluateMatcher(matcher Matcher, data any) (bool, error) {
	path := strings.TrimSpace(matcher.Path)
	if path == "" {
		path = strings.TrimSpace(matcher.Field)
	}
	if path == "" {
		path = "$"
	}
	values, err := collectPath(data, path)
	if err != nil {
		return false, err
	}
	op := normalizeOp(matcher.Op)
	if !knownOp(op) {
		return false, fmt.Errorf("matcher for %s has unknown op %q", path, matcher.Op)
	}
	expected := matcher.Value
	if expected == nil && matcher.Pattern != "" {
		expected = matcher.Pattern
	}
	var re *regexp.Regexp
	if strings.Contains(op, "regex") {
		pattern, ok := expected.(string)
		if !ok {
			return false, fmt.Errorf("matcher for %s needs a string regex", path)
		}
		re, err = regexp.Compile(pattern)
		if err != nil {
			return false, fmt.Errorf("matcher for %s: %w", path, err)
		}
	}
	switch op {
	case "exists":
		if value, ok := expected.(bool); ok && !value {
			return len(values) == 0, nil
		}
		return len(values) > 0, nil
	case "not_exists":
		return len(values) == 0, nil
	case "not_equals", "not_contains", "not_regex", "not_in":
		if len(values) == 0 {
			return false, nil
		}
		positive := strings.TrimPrefix(op, "not_")
		for _, item := range values {
			if evaluateMatcher(positive, item.value, expected, re) {
				return false, nil
			}
		}
		return true, nil
	default:
		for _, item := range values {
			if evaluateMatcher(op, item.value, expected, re) {
				return true, nil
			}
		}
		return false, nil
	}
}

func evaluateMatcher(op string, actual, expected any, re *regexp.Regexp) bool {
	op = normalizeOp(op)
	switch op {
	case "equals":
		return equalJSON(actual, expected)
	case "not_equals":
		return !equalJSON(actual, expected)
	case "contains":
		return containsValue(actual, expected)
	case "not_contains":
		return !containsValue(actual, expected)
	case "regex":
		text, ok := stringValue(actual)
		return ok && re != nil && re.MatchString(text)
	case "not_regex":
		text, ok := stringValue(actual)
		return ok && re != nil && !re.MatchString(text)
	case "in":
		list, ok := expected.([]any)
		if !ok {
			return false
		}
		if actualList, ok := actual.([]any); ok {
			for _, item := range actualList {
				for _, allowed := range list {
					if equalJSON(item, allowed) {
						return true
					}
				}
			}
			return false
		}
		for _, item := range list {
			if equalJSON(actual, item) {
				return true
			}
		}
		return false
	case "not_in":
		list, ok := expected.([]any)
		if !ok {
			return false
		}
		if actualList, ok := actual.([]any); ok {
			for _, item := range actualList {
				for _, allowed := range list {
					if equalJSON(item, allowed) {
						return false
					}
				}
			}
			return true
		}
		for _, item := range list {
			if equalJSON(actual, item) {
				return false
			}
		}
		return true
	case "prefix":
		text, ok1 := stringValue(actual)
		prefix, ok2 := stringValue(expected)
		return ok1 && ok2 && strings.HasPrefix(text, prefix)
	case "suffix":
		text, ok1 := stringValue(actual)
		suffix, ok2 := stringValue(expected)
		return ok1 && ok2 && strings.HasSuffix(text, suffix)
	case "gt", "gte", "lt", "lte":
		left, ok1 := numberValue(actual)
		right, ok2 := numberValue(expected)
		if !ok1 || !ok2 {
			return false
		}
		switch op {
		case "gt":
			return left > right
		case "gte":
			return left >= right
		case "lt":
			return left < right
		default:
			return left <= right
		}
	case "length":
		left, ok1 := lengthValue(actual)
		right, ok2 := numberValue(expected)
		return ok1 && ok2 && float64(left) == right
	default:
		return false
	}
}

func containsValue(actual, expected any) bool {
	switch value := actual.(type) {
	case string:
		needle, ok := stringValue(expected)
		return ok && strings.Contains(value, needle)
	case []any:
		for _, item := range value {
			if equalJSON(item, expected) {
				return true
			}
		}
		return false
	case map[string]any:
		key, ok := expected.(string)
		if !ok {
			return false
		}
		_, exists := value[key]
		return exists
	default:
		return false
	}
}

func normalizeOp(op string) string {
	op = strings.ToLower(strings.TrimSpace(op))
	switch op {
	case "", "is", "eq", "==":
		return "equals"
	case "neq", "not_eq", "!=", "is_not":
		return "not_equals"
	case "has", "includes":
		return "contains"
	case "not_has", "excludes":
		return "not_contains"
	case "match", "matches", "matches_regex", "regex_match":
		return "regex"
	case "not_match", "not_matches", "regex_not_match":
		return "not_regex"
	case "in_set", "one_of":
		return "in"
	case "not_one_of":
		return "not_in"
	case "starts_with":
		return "prefix"
	case "ends_with":
		return "suffix"
	default:
		return op
	}
}

func knownOp(op string) bool {
	switch normalizeOp(op) {
	case "equals", "not_equals", "contains", "not_contains",
		"regex", "not_regex", "exists", "not_exists",
		"in", "not_in", "prefix", "suffix",
		"gt", "gte", "lt", "lte", "length":
		return true
	default:
		return false
	}
}
