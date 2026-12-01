package ruleexplain

// BuildView renders a stored alert explanation for a viewer. Rule conditions
// and field names remain visible because they explain why the alert fired, but
// the original sample is omitted unless the viewer's scope covers the field.
// BuildView intentionally does not accept a Rule: old alerts must continue to
// show the snapshot captured when they fired.
func BuildView(alert Alert, scope Scope) View {
	conditions := make([]ConditionView, 0, len(alert.Explanation.Conditions))
	for _, condition := range alert.Explanation.Conditions {
		allowed := scopeAllows(scope.Fields, condition.Field)
		view := ConditionView{
			Field:      condition.Field,
			Comparison: condition.Comparison,
			Matched:    condition.Matched,
			Restricted: !allowed,
		}
		if allowed {
			view.Sample = condition.Sample
		}
		conditions = append(conditions, view)
	}

	return View{
		AlertID:       alert.ID,
		EventID:       alert.EventID,
		RuleID:        alert.Explanation.RuleID,
		RuleVersion:   alert.Explanation.RuleVersion,
		RuleName:      alert.Explanation.RuleName,
		FinalPriority: alert.Explanation.FinalPriority,
		Conditions:    conditions,
	}
}

func scopeAllows(patterns []string, field string) bool {
	for _, pattern := range patterns {
		if pattern == "*" || pattern == field {
			return true
		}
		if len(pattern) > 0 && pattern[len(pattern)-1] == '*' {
			if hasPrefix(field, pattern[:len(pattern)-1]) {
				return true
			}
		}
	}
	return false
}
