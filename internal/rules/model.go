package rules

// ValueType is the JSON value type a rule applies to.
type ValueType string

const (
	TypeString  ValueType = "string"
	TypeNumber  ValueType = "number"
	TypeBoolean ValueType = "boolean"
	TypeAny     ValueType = "*"
)

// Action is the masking strategy applied by a rule.
type Action string

const (
	ActionMask   Action = "mask"
	ActionHash   Action = "hash"
	ActionRemove Action = "remove"
	ActionKeep   Action = "keep"
)

// ActionParams carries optional parameters for mask actions.
type ActionParams struct {
	// MaskChar is the replacement character for mask/partial masking.
	MaskChar string `json:"maskChar,omitempty"`
	// KeepPrefix keeps the first N characters of a string visible.
	KeepPrefix int `json:"keepPrefix,omitempty"`
	// KeepSuffix keeps the last N characters of a string visible.
	KeepSuffix int `json:"keepSuffix,omitempty"`
}

// Exception skips the rule when a context field equals one of the values.
// For example: ContextPath "env" with Values ["dev"] means the rule is not
// applied when the log entry's top-level "env" field is "dev".
type Exception struct {
	ContextPath string   `json:"contextPath"`
	Values      []string `json:"values"`
}

// Rule describes a single desensitization rule.
type Rule struct {
	ID         string       `json:"id"`
	Name       string       `json:"name"`
	FieldPath  string       `json:"fieldPath"`
	ValueType  ValueType    `json:"valueType"`
	Action     Action       `json:"action"`
	Params     ActionParams `json:"params"`
	Exceptions []Exception  `json:"exceptions,omitempty"`
	// Priority: lower number = higher precedence. Rules are evaluated in
	// ascending priority order; the first applicable rule wins.
	Priority int  `json:"priority"`
	Enabled  bool `json:"enabled"`
}

// Severity levels for validation findings.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

// Issue is a single validation finding.
type Issue struct {
	RuleID    string   `json:"ruleId,omitempty"`
	Severity  Severity `json:"severity"`
	Code      string   `json:"code"`
	Message   string   `json:"message"`
	RuleIDs   []string `json:"ruleIds,omitempty"`
	FieldPath string   `json:"fieldPath,omitempty"`
}

// Conflict describes two rules that target the same field.
type Conflict struct {
	FieldPath string   `json:"fieldPath"`
	RuleIDs   []string `json:"ruleIds"`
	// Resolved is true when differing priorities make ordering deterministic.
	Resolved bool   `json:"resolved"`
	Detail   string `json:"detail"`
}

// Report is the full validation result for a rule set.
type Report struct {
	Errors      int        `json:"errors"`
	Warnings    int        `json:"warnings"`
	Issues      []Issue    `json:"issues"`
	Conflicts   []Conflict `json:"conflicts"`
	Publishable bool       `json:"publishable"`
}
