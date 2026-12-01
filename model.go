package main

import "time"

// RuleFile 是规则包内的一个规则文件，内容为 JSON 文本。
type RuleFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Digest  string `json:"digest"`
}

// RuleDef 是规则文件内容解析后的结构，pattern 必须是合法正则。
type RuleDef struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Pattern  string `json:"pattern"`
	Severity string `json:"severity"`
}

// Version 是规则包的一个不可变版本。
type Version struct {
	Package   string            `json:"package"`
	Version   string            `json:"version"`
	Files     map[string]string `json:"files"` // path -> content
	Digest    string            `json:"digest"`
	CreatedAt time.Time         `json:"created_at"`
}

// ChangeSummary 描述两个版本之间的差异。
type ChangeSummary struct {
	FromVersion string   `json:"from_version"`
	ToVersion   string   `json:"to_version"`
	FromDigest  string   `json:"from_digest"`
	ToDigest    string   `json:"to_digest"`
	Added       []string `json:"added"`
	Removed     []string `json:"removed"`
	Modified    []string `json:"modified"`
}

// 发布状态。
const (
	StatusPublishing = "publishing" // 已创建，等待节点确认
	StatusSuccess    = "success"    // 全部目标节点确认完成
	StatusRolledBack = "rolled_back"
)

// NodeAck 记录单个目标节点对某次发布的确认。
type NodeAck struct {
	Node    string    `json:"node"`
	Digest  string    `json:"digest"`
	Acked   bool      `json:"acked"`
	AckedAt time.Time `json:"acked_at,omitempty"`
}

// Release 是一次规则包版本发布（可为全量或灰度）。
type Release struct {
	ID            string        `json:"id"`
	Package       string        `json:"package"`
	FromVersion   string        `json:"from_version"`
	ToVersion     string        `json:"to_version"`
	Digest        string        `json:"digest"` // 目标版本内容摘要
	Gray          bool          `json:"gray"`   // 是否灰度发布
	TargetNodes   []string      `json:"target_nodes"`
	Acks          []NodeAck     `json:"acks"`
	Status        string        `json:"status"`
	RollbackOf    string        `json:"rollback_of,omitempty"`
	ChangeSummary ChangeSummary `json:"change_summary"`
	CreatedAt     time.Time     `json:"created_at"`
	FinishedAt    time.Time     `json:"finished_at,omitempty"`
}

// NodeState 是节点当前运行状态，用于回答“服务器在跑哪个版本”。
type NodeState struct {
	Node    string    `json:"node"`
	Package string    `json:"package"`
	Version string    `json:"version"`
	Digest  string    `json:"digest"`
	Updated time.Time `json:"updated_at"`
}
