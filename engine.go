package ruleexplain

import "regexp"

// Evaluate checks one event against one rule and returns an alert only when the
// rule matches. The returned alert contains a complete snapshot of the rule
// conditions and the matched field samples, so it is unaffected by later rule
// edits.
func Evaluate(event Event, rule Rule) (Alert, bool, error) {
	if rule.ID == "" {
		return Alert{}, false, &EvaluationError{Message: "rule id is required"}
	}
	if rule.Version == "" {
		return Alert{}, false, &EvaluationError{Message: "rule version is required"}
	}
	if len(rule.Conditions) == 0 {
		return Alert{}, false, &EvaluationError{Message: "rule must contain at least one condition"}
	}

	match := rule.Match
	if match == "" {
		match = "all"
	}
	if match != "all" && match != "any" {
		return Alert{}, false, &EvaluationError{Message: "unsupported match mode: " + match}
	}

	explanations := make([]ConditionExplanation, 0, len(rule.Conditions))
	for _, condition := range rule.Conditions {
		explanation, err := evaluateCondition(event.Fields, condition)
		if err != nil {
			return Alert{}, false, err
		}
		explanations = append(explanations, explanation)
	}

	matched := false
	if match == "any" {
		for _, explanation := range explanations {
			if explanation.Matched {
				matched = true
				break
			}
		}
	} else {
		matched = true
		for _, explanation := range explanations {
			if !explanation.Matched {
				matched = false
				break
			}
		}
	}
	if !matched {
		return Alert{}, false, nil
	}

	alert := Alert{
		ID:         event.ID + ":" + rule.ID + ":" + rule.Version,
		EventID:    event.ID,
		OccurredAt: event.OccurredAt,
		Explanation: Explanation{
			RuleID:        rule.ID,
			RuleVersion:   rule.Version,
			RuleName:      rule.Name,
			Match:         match,
			FinalPriority: rule.Priority,
			Conditions:    explanations,
		},
	}
	return alert, true, nil
}

func evaluateCondition(fields map[string]string, condition Condition) (ConditionExplanation, error) {
	if condition.Field == "" {
		return ConditionExplanation{}, &EvaluationError{Message: "condition field is required"}
	}

	operator := condition.Operator
	switch operator {
	case "equals", "eq":
		operator = "equals"
	case "contains":
	case "prefix", "starts_with":
		operator = "prefix"
	case "suffix", "ends_with":
		operator = "suffix"
	case "regexp", "regex":
		operator = "regexp"
	case "exists":
	default:
		return ConditionExplanation{}, &EvaluationError{
			Message: "unsupported operator " + condition.Operator + " for field " + condition.Field,
		}
	}

	value, present := fields[condition.Field]
	matched := false
	var matchStart, matchEnd int

	switch operator {
	case "exists":
		matched = present
		matchEnd = len(value)
	case "regexp":
		expression, err := regexp.Compile(condition.Value)
		if err != nil {
			return ConditionExplanation{}, &EvaluationError{
				Message: "invalid regular expression for field " + condition.Field + ": " + err.Error(),
			}
		}
		if present {
			location := expression.FindStringIndex(value)
			if location != nil {
				matched = true
				matchStart, matchEnd = location[0], location[1]
			}
		}
	default:
		if present {
			switch operator {
			case "equals":
				matched = value == condition.Value
			case "contains":
				matched = containsAt(value, condition.Value) >= 0
			case "prefix":
				matched = hasPrefix(value, condition.Value)
			case "suffix":
				matched = hasSuffix(value, condition.Value)
			}
			if matched {
				switch operator {
				case "equals", "contains":
					matchStart = containsAt(value, condition.Value)
				case "prefix":
					matchStart = 0
				case "suffix":
					matchStart = len(value) - len(condition.Value)
				}
				matchEnd = matchStart + len(condition.Value)
			}
		}
	}

	comparison := describeCondition(operator, condition.Value)
	sample := ""
	if present && value != "" {
		sample = snippet(value, matchStart, matchEnd, matched)
	}

	return ConditionExplanation{
		Field:      condition.Field,
		Operator:   operator,
		Value:      condition.Value,
		Comparison: comparison,
		Matched:    matched,
		Sample:     sample,
	}, nil
}

func describeCondition(operator, value string) string {
	switch operator {
	case "exists":
		return "exists"
	case "regexp":
		return "matches /" + value + "/"
	case "contains":
		return "contains " + quote(value)
	case "prefix":
		return "starts with " + quote(value)
	case "suffix":
		return "ends with " + quote(value)
	default:
		return "equals " + quote(value)
	}
}

func quote(value string) string {
	output := make([]byte, 0, len(value)+2)
	output = append(output, '"')
	for index := 0; index < len(value); index++ {
		switch value[index] {
		case '\\', '"':
			output = append(output, '\\', value[index])
		case '\n':
			output = append(output, '\\', 'n')
		case '\r':
			output = append(output, '\\', 'r')
		case '\t':
			output = append(output, '\\', 't')
		default:
			output = append(output, value[index])
		}
	}
	output = append(output, '"')
	return string(output)
}

func containsAt(value, part string) int {
	if part == "" {
		return 0
	}
	limit := len(value) - len(part)
	for index := 0; index <= limit; index++ {
		if value[index:index+len(part)] == part {
			return index
		}
	}
	return -1
}

func hasPrefix(value, prefix string) bool {
	return len(value) >= len(prefix) && value[:len(prefix)] == prefix
}

func hasSuffix(value, suffix string) bool {
	return len(value) >= len(suffix) && value[len(value)-len(suffix):] == suffix
}

func snippet(value string, matchStart, matchEnd int, matched bool) string {
	const (
		contextBytes = 28
		maxBytes     = 120
	)

	if !matched {
		matchStart = 0
		matchEnd = 0
	}

	start := matchStart - contextBytes
	if start < 0 {
		start = 0
	}
	end := matchEnd + contextBytes
	if end > len(value) {
		end = len(value)
	}
	if end-start > maxBytes {
		end = start + maxBytes
	}

	start = runeBoundaryBefore(value, start)
	end = runeBoundaryAfter(value, end)
	if end < start {
		end = start
	}

	output := value[start:end]
	if start > 0 {
		output = "..." + output
	}
	if end < len(value) {
		output += "..."
	}
	return output
}

func runeBoundaryBefore(value string, index int) int {
	if index >= len(value) {
		return len(value)
	}
	for index > 0 && value[index]&0xc0 == 0x80 {
		index--
	}
	return index
}

func runeBoundaryAfter(value string, index int) int {
	if index <= 0 {
		return 0
	}
	if index > len(value) {
		index = len(value)
	}
	for index < len(value) && value[index]&0xc0 == 0x80 {
		index++
	}
	return index
}
