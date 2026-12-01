package main

import (
	"fmt"
	"regexp"
)

// compiledRule 把规则与其编译后的正则绑定，避免每次匹配重复编译。
type compiledRule struct {
	rule Rule
	re   *regexp.Regexp
}

// compileRuleSet 编译参与测试的规则集合。pattern 非法时返回错误。
func compileRuleSet(rules []Rule) ([]compiledRule, error) {
	compiled := make([]compiledRule, 0, len(rules))
	for _, rule := range rules {
		re, err := regexp.Compile(rule.Pattern)
		if err != nil {
			return nil, fmt.Errorf("规则 %s(%s) 正则非法: %w", rule.ID, rule.Name, err)
		}
		compiled = append(compiled, compiledRule{rule: rule, re: re})
	}
	return compiled, nil
}

// matchedIDs 返回输入命中的全部规则 ID，保持规则切片顺序，结果稳定。
func matchedIDs(compiled []compiledRule, input string) []string {
	ids := make([]string, 0)
	for _, item := range compiled {
		if item.re.MatchString(input) {
			ids = append(ids, item.rule.ID)
		}
	}
	return ids
}

func containsID(ids []string, target string) bool {
	for _, id := range ids {
		if id == target {
			return true
		}
	}
	return false
}

// evaluateSample 对单条样本执行判定。
// targetID 为被测规则 ID；compiled 为包含被测规则在内的全部启用规则集合
// （草稿测试时，被测规则以草稿内容替换已保存版本）。
func evaluateSample(sample Sample, targetID string, compiled []compiledRule) SampleResult {
	result := SampleResult{
		SampleID:    sample.ID,
		Kind:        sample.Kind,
		Input:       sample.Input,
		MatchedRule: matchedIDs(compiled, sample.Input),
	}
	targetHit := containsID(result.MatchedRule, targetID)

	switch sample.Kind {
	case SamplePositive:
		// 正向样本期望命中被测规则；被其他规则抢先或同时命中视为冲突。
		switch {
		case targetHit && len(result.MatchedRule) == 1:
			result.Verdict = VerdictHit
			result.Passed = true
			result.Reason = "正向样本命中被测规则"
		case targetHit:
			result.Verdict = VerdictConflict
			result.Reason = fmt.Sprintf("正向样本同时命中其他规则: %v", result.MatchedRule)
		default:
			result.Verdict = VerdictMiss
			result.Reason = "正向样本未命中被测规则"
		}
	case SampleNegative:
		// 反向样本期望不命中任何规则；命中被测规则是漏报之外的误判，
		// 命中其他规则则说明规则集合之间存在冲突。
		switch {
		case len(result.MatchedRule) == 0:
			result.Verdict = VerdictHit
			result.Passed = true
			result.Reason = "反向样本未命中任何规则"
		case containsID(result.MatchedRule, targetID):
			result.Verdict = VerdictMiss
			result.Passed = false
			result.Reason = fmt.Sprintf("反向样本被被测规则误判: %v", result.MatchedRule)
		default:
			result.Verdict = VerdictConflict
			result.Passed = false
			result.Reason = fmt.Sprintf("反向样本与其他规则冲突: %v", result.MatchedRule)
		}
	case SampleBoundary:
		// 边界样本期望恰好只命中被测规则；多规则竞争即冲突，未命中即未命中。
		switch {
		case targetHit && len(result.MatchedRule) == 1:
			result.Verdict = VerdictHit
			result.Passed = true
			result.Reason = "边界样本精确命中被测规则"
		case targetHit:
			result.Verdict = VerdictConflict
			result.Reason = fmt.Sprintf("边界样本命中多个规则，存在竞争: %v", result.MatchedRule)
		default:
			result.Verdict = VerdictMiss
			result.Reason = "边界样本未命中被测规则"
		}
	default:
		result.Verdict = VerdictMiss
		result.Reason = "未知样本类型: " + sample.Kind
	}
	return result
}

// runEvaluation 编译规则集合并批量评估样本，汇总计数。
func runEvaluation(target Rule, rules []Rule, samples []Sample) ([]SampleResult, error) {
	compiled, err := compileRuleSet(rules)
	if err != nil {
		return nil, err
	}
	results := make([]SampleResult, 0, len(samples))
	for _, sample := range samples {
		results = append(results, evaluateSample(sample, target.ID, compiled))
	}
	return results, nil
}
