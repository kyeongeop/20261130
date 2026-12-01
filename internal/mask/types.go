package mask

import "time"

// FieldRule 按字段名（小写子串）命中的规则。
type FieldRule struct {
	Pattern     string `json:"pattern"`
	Category    string `json:"category"`
	Overridable bool   `json:"overridable"`
}

// ValueRule 按正则命中值内容的规则。
type ValueRule struct {
	Name        string `json:"name"`
	Category    string `json:"category"`
	Overridable bool   `json:"overridable"`
	Regex       string `json:"regex"`
}

// GenericTokenConfig 控制高熵真实令牌的兜底识别。
type GenericTokenConfig struct {
	Enabled      bool    `json:"enabled"`
	Category     string  `json:"category"`
	MinLength    int     `json:"min_length"`
	MinEntropy   float64 `json:"min_entropy"`
	MinCharClass int     `json:"min_char_classes"`
}

// RuleSet 是脱敏规则的完整定义。
type RuleSet struct {
	Version      int                `json:"version"`
	Description  string             `json:"description"`
	FieldRules   []FieldRule        `json:"field_rules"`
	ValueRules   []ValueRule        `json:"value_rules"`
	GenericToken GenericTokenConfig `json:"generic_token_detection"`

	// hash 与 loadedAt 不参与 JSON 序列化，仅在加载时记录。
	hash     string
	loadedAt time.Time
}

// Hash 返回规则文件原始字节的 SHA-256，用于判断规则是否变化。
func (r *RuleSet) Hash() string { return r.hash }

// VersionAt 返回规则版本与加载时间。
func (r *RuleSet) VersionAt() (int, time.Time) { return r.Version, r.loadedAt }

// Span 描述原始文本中的一个命中区间（字节偏移，左闭右开）。
type Span struct {
	Start       int
	End         int
	Category    string
	Overridable bool
	Source      string
}

// Exception 是基于字段、值和周围上下文的保留例外。
type Exception struct {
	ID          string            `json:"id"`
	Field       string            `json:"field,omitempty"`
	Value       string            `json:"value"`
	Context     map[string]string `json:"context,omitempty"`
	ContextText string            `json:"context_text,omitempty"`
	Note        string            `json:"note,omitempty"`
	CreatedAt   time.Time         `json:"created_at"`
	RuleVersion int               `json:"rule_version"`
	RuleHash    string            `json:"rule_hash"`

	// 最近一次基于当前规则重新评估的结果。
	Status        string    `json:"status"`
	InvalidReason string    `json:"invalid_reason,omitempty"`
	EvaluatedAt   time.Time `json:"evaluated_at,omitempty"`
}

// ExceptionStore 是例外清单文件的根结构。
type ExceptionStore struct {
	RuleVersion int         `json:"rule_version"`
	RuleHash    string      `json:"rule_hash"`
	UpdatedAt   time.Time   `json:"updated_at"`
	Exceptions  []Exception `json:"exceptions"`
}

// 例外评估状态。
const (
	StatusActive     = "active"
	StatusInvalid    = "invalid"
	StatusUnverified = "unverified"
)

// 失效原因。
const (
	ReasonHardSecret       = "matched_non_overridable_rule"
	ReasonValueNotDetected = "value_no_longer_sensitive"
	ReasonContextMismatch  = "context_not_observed"
)

// Stats 汇总一次脱敏运行的结果。
type Stats struct {
	Lines           int `json:"lines"`
	Masked          int `json:"masked"`
	KeptByException int `json:"kept_by_exception"`
	BlockedHard     int `json:"blocked_by_hard_rule"`
}
