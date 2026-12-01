package ruleexplain

// Rule is a versioned detection rule. Version should be changed whenever
// conditions or priority change so alerts can identify the exact revision.
type Rule struct {
	ID         string      `json:"id"`
	Version    string      `json:"version"`
	Name       string      `json:"name,omitempty"`
	Priority   int         `json:"priority"`
	Match      string      `json:"match,omitempty"`
	Conditions []Condition `json:"conditions"`
}

// Condition describes one field comparison. Match defaults to "all"; the
// other supported value is "any".
type Condition struct {
	Field    string `json:"field"`
	Operator string `json:"operator"`
	Value    string `json:"value,omitempty"`
}

// Event is the normalized record that is evaluated by rules. Extra fields are
// allowed but are never copied wholesale into an alert explanation.
type Event struct {
	ID         string            `json:"id"`
	OccurredAt string            `json:"occurred_at,omitempty"`
	Fields     map[string]string `json:"fields"`
}

// Alert stores the explanation as it was at detection time. Consumers must
// render Alert.Explanation rather than re-evaluating the current rule.
type Alert struct {
	ID          string      `json:"id"`
	EventID     string      `json:"event_id"`
	OccurredAt  string      `json:"occurred_at,omitempty"`
	Explanation Explanation `json:"explanation"`
}

// Explanation is the immutable alert-time snapshot.
type Explanation struct {
	RuleID        string                 `json:"rule_id"`
	RuleVersion   string                 `json:"rule_version"`
	RuleName      string                 `json:"rule_name,omitempty"`
	Match         string                 `json:"match"`
	FinalPriority int                    `json:"final_priority"`
	Conditions    []ConditionExplanation `json:"conditions"`
}

// ConditionExplanation records every evaluated condition, including a field
// comparison that did not match.
type ConditionExplanation struct {
	Field      string `json:"field"`
	Operator   string `json:"operator"`
	Value      string `json:"value,omitempty"`
	Comparison string `json:"comparison"`
	Matched    bool   `json:"matched"`
	Sample     string `json:"sample,omitempty"`
}

// Scope is the set of fields whose original samples the viewer may see. An
// empty scope exposes no samples. The wildcard "*" exposes all samples, and a
// trailing "*" authorizes fields with that prefix.
type Scope struct {
	Fields []string `json:"fields"`
}

// View is a safe presentation of a stored explanation.
type View struct {
	AlertID       string          `json:"alert_id"`
	EventID       string          `json:"event_id"`
	RuleID        string          `json:"rule_id"`
	RuleVersion   string          `json:"rule_version"`
	RuleName      string          `json:"rule_name,omitempty"`
	FinalPriority int             `json:"final_priority"`
	Conditions    []ConditionView `json:"conditions"`
}

// ConditionView keeps field metadata visible while withholding the matched
// original when the viewer is not authorized for that field.
type ConditionView struct {
	Field      string `json:"field"`
	Comparison string `json:"comparison"`
	Matched    bool   `json:"matched"`
	Sample     string `json:"sample,omitempty"`
	Restricted bool   `json:"restricted,omitempty"`
}

// EvaluationError reports invalid rules or unsupported comparisons.
type EvaluationError struct {
	Message string
}

func (e *EvaluationError) Error() string {
	return e.Message
}
