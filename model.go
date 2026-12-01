package main

// Rule 是一条检测规则。每次保存都会生成新版本，版本号单调递增。
type Rule struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Pattern   string `json:"pattern"` // Go regexp 语法，对 Sample.Input 做部分匹配
	Enabled   bool   `json:"enabled"`
	Version   int    `json:"version"`
	UpdatedAt string `json:"updatedAt"`
}

const (
	// SamplePositive 正向样本：期望命中被测规则。
	SamplePositive = "positive"
	// SampleNegative 反向样本：期望不命中任何规则。
	SampleNegative = "negative"
	// SampleBoundary 边界样本：期望命中被测规则，且不与其他规则冲突。
	SampleBoundary = "boundary"
)

// Sample 是一条本地测试样本。
type Sample struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"` // positive | negative | boundary
	Input       string `json:"input"`
	Description string `json:"description"`
}

const (
	// VerdictHit 命中：结果与样本期望一致。
	VerdictHit = "hit"
	// VerdictMiss 未命中：结果与样本期望不一致。
	VerdictMiss = "miss"
	// VerdictConflict 冲突：样本被非预期规则命中，或边界样本引发规则间竞争。
	VerdictConflict = "conflict"
)

// SampleResult 是单条样本在一次测试运行中的判定结果。
type SampleResult struct {
	SampleID    string   `json:"sampleId"`
	Kind        string   `json:"kind"`
	Input       string   `json:"input"`
	Verdict     string   `json:"verdict"`     // hit | miss | conflict
	Passed      bool     `json:"passed"`      // 是否符合样本期望
	MatchedRule []string `json:"matchedRule"` // 实际命中的规则 ID 列表
	Reason      string   `json:"reason"`
}

// RunRequest 是一次测试运行的请求体。
type RunRequest struct {
	// Draft 是编辑页当前尚未保存的规则草稿；为空时使用已保存规则。
	Draft *Rule `json:"draft,omitempty"`
	// RuleID 指定已保存的被测规则；提供 Draft 时可省略。
	RuleID string `json:"ruleId,omitempty"`
	// SampleIDs 限定本次运行的样本；为空表示运行全部样本。
	SampleIDs []string `json:"sampleIds,omitempty"`
}

// TestRun 是一次测试运行的完整记录，测试历史按时间倒序保留。
type TestRun struct {
	ID           string         `json:"id"`
	RuleID       string         `json:"ruleId"`
	RuleVersion  int            `json:"ruleVersion"` // 被测规则的版本，草稿为当前已保存版本
	Draft        bool           `json:"draft"`       // 是否针对未保存草稿运行
	RuleSnapshot Rule           `json:"ruleSnapshot"`
	RanAt        string         `json:"ranAt"`
	Total        int            `json:"total"`
	Passed       int            `json:"passed"`
	Hit          int            `json:"hit"`
	Miss         int            `json:"miss"`
	Conflict     int            `json:"conflict"`
	Results      []SampleResult `json:"results"`
}

// StoreFile 是落盘 JSON 的顶层结构。
type StoreFile struct {
	Rules   []Rule    `json:"rules"`
	Samples []Sample  `json:"samples"`
	Runs    []TestRun `json:"runs"`
}
