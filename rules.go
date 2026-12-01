package main

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
)

// Rule 描述一条脱敏规则：命中 pattern 的内容会被替换为 replacement。
type Rule struct {
	Name        string `json:"name"`
	Pattern     string `json:"pattern"`
	Replacement string `json:"replacement"`

	re *regexp.Regexp
}

// LoadRules 从 JSON 文件加载规则并预编译正则。
func LoadRules(path string) ([]*Rule, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read rules: %w", err)
	}
	var rules []*Rule
	if err := json.Unmarshal(data, &rules); err != nil {
		return nil, fmt.Errorf("parse rules: %w", err)
	}
	for i, r := range rules {
		if r.Name == "" {
			return nil, fmt.Errorf("rule %d: empty name", i)
		}
		re, err := regexp.Compile(r.Pattern)
		if err != nil {
			return nil, fmt.Errorf("rule %q: %w", r.Name, err)
		}
		r.re = re
	}
	return rules, nil
}

// RuleHit 记录一条规则在单行上的命中情况。
type RuleHit struct {
	Rule  string `json:"rule"`
	Count int    `json:"count"`
}

// MaskLine 对单行日志依次应用规则，返回脱敏后的文本与各规则命中次数。
func MaskLine(line string, rules []*Rule) (string, []RuleHit) {
	hits := make([]RuleHit, 0, len(rules))
	out := line
	for _, r := range rules {
		matches := r.re.FindAllStringIndex(out, -1)
		if len(matches) == 0 {
			continue
		}
		out = r.re.ReplaceAllString(out, r.Replacement)
		hits = append(hits, RuleHit{Rule: r.Name, Count: len(matches)})
	}
	return out, hits
}
