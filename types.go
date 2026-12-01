package desensitize

import "errors"

const (
	// Version is the report and bundle schema version.
	Version = 1

	// StatusPassed means every sample was sanitized and its rule semantics
	// stayed intact.
	StatusPassed = "passed"
	// StatusFailed means at least one sample failed verification.
	StatusFailed = "failed"
)

var (
	// ErrSemanticChanged is returned when a sanitized sample no longer
	// produces the same rule result (or the expected result) as the original.
	ErrSemanticChanged = errors.New("desensitized sample changed rule semantics")
	// ErrInvalidPolicy is returned for malformed or unsafe policies.
	ErrInvalidPolicy = errors.New("invalid desensitization policy")
)

// Policy describes the transformations applied before samples are shared.
type Policy struct {
	Version           int                `json:"version"`
	FieldReplacements []FieldReplacement `json:"field_replacements"`
	TokenMasks        []TokenMask        `json:"token_masks"`
	ContextExceptions []ContextException `json:"context_exceptions"`
}

// FieldReplacement replaces the value at a JSON path with a fixed value.
// Paths accepts dot notation ("user.email"), bracket notation
// ("events[0].token") and JSON pointers ("/user/email"). A "*" segment
// matches every child of an object or array.
type FieldReplacement struct {
	ID          string   `json:"id,omitempty"`
	Path        string   `json:"path,omitempty"`
	Paths       []string `json:"paths,omitempty"`
	Field       string   `json:"field,omitempty"`
	Fields      []string `json:"fields,omitempty"`
	Replacement any      `json:"replacement"`
	Value       any      `json:"value,omitempty"`
}

// TokenMask masks token-like substrings in string values. When Pattern is
// empty and Paths is non-empty, the entire string at each path is masked.
// When both are empty, the built-in token patterns are applied to every
// string in the sample.
type TokenMask struct {
	ID          string   `json:"id,omitempty"`
	Path        string   `json:"path,omitempty"`
	Paths       []string `json:"paths,omitempty"`
	Field       string   `json:"field,omitempty"`
	Fields      []string `json:"fields,omitempty"`
	Pattern     string   `json:"pattern,omitempty"`
	Regex       string   `json:"regex,omitempty"`
	Group       int      `json:"group,omitempty"`
	Replacement string   `json:"replacement,omitempty"`
	KeepPrefix  int      `json:"keep_prefix,omitempty"`
	KeepSuffix  int      `json:"keep_suffix,omitempty"`
	MaskChar    string   `json:"mask_char,omitempty"`
}

// ContextException preserves data that is safe because of its surrounding
// context. Scope "field" (the default) protects a whole value; scope "match"
// protects only the substrings matched by Pattern.
type ContextException struct {
	ID      string      `json:"id,omitempty"`
	Path    string      `json:"path,omitempty"`
	Paths   []string    `json:"paths,omitempty"`
	Field   string      `json:"field,omitempty"`
	Fields  []string    `json:"fields,omitempty"`
	Reason  string      `json:"reason,omitempty"`
	Scope   string      `json:"scope,omitempty"`
	Pattern string      `json:"pattern,omitempty"`
	Regex   string      `json:"regex,omitempty"`
	Equals  any         `json:"equals,omitempty"`
	When    []Condition `json:"when,omitempty"`
}

// Condition limits a context exception. The default operator is "equals".
// Supported operators match Matcher operators, including "exists",
// "contains" and "regex".
type Condition struct {
	Path     string `json:"path,omitempty"`
	Field    string `json:"field,omitempty"`
	Op       string `json:"op,omitempty"`
	Value    any    `json:"value,omitempty"`
	Equals   any    `json:"equals,omitempty"`
	Regex    string `json:"regex,omitempty"`
	Contains string `json:"contains,omitempty"`
}

// Sample is one detection-rule sample. Data is the arbitrary JSON payload
// that may contain user data.
type Sample struct {
	ID       string `json:"id"`
	RuleID   string `json:"rule_id,omitempty"`
	Expected *bool  `json:"expected_match,omitempty"`
	Data     any    `json:"data"`
}

// Rule is a simple all/any matcher used to verify that sanitization did not
// change detection semantics.
type Rule struct {
	ID          string    `json:"id"`
	Description string    `json:"description,omitempty"`
	Mode        string    `json:"mode,omitempty"`
	Matchers    []Matcher `json:"matchers"`
}

// Matcher compares one field (or wildcard path) with a value using Op.
// Supported operators: equals, not_equals, contains, not_contains, regex,
// not_regex, exists, not_exists, in, not_in, prefix, suffix, gt, gte, lt, lte.
type Matcher struct {
	Path    string `json:"path,omitempty"`
	Field   string `json:"field,omitempty"`
	Op      string `json:"op,omitempty"`
	Value   any    `json:"value,omitempty"`
	Pattern string `json:"pattern,omitempty"`
}

// Bundle is the canonical input file format.
type Bundle struct {
	Version int      `json:"version,omitempty"`
	Policy  *Policy  `json:"policy,omitempty"`
	Rules   []Rule   `json:"rules,omitempty"`
	Samples []Sample `json:"samples"`
}

// OutputBundle is the shared, sanitized sample file format.
type OutputBundle struct {
	Version int               `json:"version"`
	Samples []SanitizedSample `json:"samples"`
}

// SanitizedSample is the safe representation emitted by an export.
type SanitizedSample struct {
	ID       string `json:"id"`
	RuleID   string `json:"rule_id,omitempty"`
	Expected *bool  `json:"expected_match,omitempty"`
	Data     any    `json:"data"`
}

// Report is persisted next to the sanitized samples. It intentionally never
// contains original sensitive values.
type Report struct {
	Version          int            `json:"version"`
	Status           string         `json:"status"`
	Source           string         `json:"source,omitempty"`
	Output           string         `json:"output,omitempty"`
	Policy           string         `json:"policy,omitempty"`
	GeneratedAt      string         `json:"generated_at,omitempty"`
	SemanticsChanged bool           `json:"semantics_changed"`
	Message          string         `json:"message,omitempty"`
	Summary          ReportSummary  `json:"summary"`
	Samples          []SampleReport `json:"samples"`
}

// ReportSummary aggregates transformation and verification counters.
type ReportSummary struct {
	Samples           int `json:"samples"`
	Passed            int `json:"passed"`
	Failed            int `json:"failed"`
	FieldReplacements int `json:"field_replacements"`
	TokensMasked      int `json:"tokens_masked"`
	ExceptionsApplied int `json:"exceptions_applied"`
	SemanticChanges   int `json:"semantic_changes"`
	RulesTested       int `json:"rules_tested"`
}

// SampleReport records what happened to one sample without retaining PII.
type SampleReport struct {
	ID                string            `json:"id"`
	Status            string            `json:"status"`
	Message           string            `json:"message,omitempty"`
	SemanticsChanged  bool              `json:"semantics_changed"`
	FieldReplacements []ActionReport    `json:"field_replacements,omitempty"`
	TokenMasks        []ActionReport    `json:"token_masks,omitempty"`
	ContextExceptions []ExceptionReport `json:"context_exceptions,omitempty"`
	RuleTests         []RuleTestReport  `json:"rule_tests,omitempty"`
}

// ActionReport identifies a transformation and how many values it touched.
type ActionReport struct {
	RuleID string   `json:"rule_id,omitempty"`
	Paths  []string `json:"paths,omitempty"`
	Count  int      `json:"count"`
}

// ExceptionReport records an exception that was actually applied.
type ExceptionReport struct {
	ID     string   `json:"id,omitempty"`
	Reason string   `json:"reason,omitempty"`
	Paths  []string `json:"paths,omitempty"`
	Count  int      `json:"count"`
}

// RuleTestReport is the before/after result for one rule.
type RuleTestReport struct {
	RuleID   string `json:"rule_id"`
	Expected *bool  `json:"expected,omitempty"`
	Before   bool   `json:"before"`
	After    bool   `json:"after"`
	Passed   bool   `json:"passed"`
	Message  string `json:"message,omitempty"`
}

// Result contains the data an export should write plus its report.
type Result struct {
	Samples []SanitizedSample
	Report  *Report
}

// FileOptions configures an export that reads and writes repository files.
type FileOptions struct {
	PolicyPath string
	InputPath  string
	RulesPath  string
	OutputPath string
	ReportPath string
}
