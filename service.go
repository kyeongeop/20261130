package main

import (
	"fmt"
	"time"
)

// Service 编排规则、样本与测试引擎，并负责落盘测试历史。
type Service struct {
	store *Store
}

func NewService(store *Store) *Service {
	return &Service{store: store}
}

// RunTests 执行一次样本测试。
// draft 非空时针对编辑页草稿运行（规则版本仍记录当前已保存版本），
// 为空时针对已保存的目标规则运行。sampleIDs 为空表示运行全部样本。
func (s *Service) RunTests(req RunRequest) (TestRun, error) {
	data := s.store.Snapshot()

	var target Rule
	draftRun := req.Draft != nil
	if draftRun {
		saved, err := s.store.GetRule(req.Draft.ID)
		if err != nil {
			return TestRun{}, fmt.Errorf("草稿对应规则不存在: %w", err)
		}
		target = *req.Draft
		// 草稿尚未保存，版本号沿用当前已保存版本。
		target.Version = saved.Version
		target.UpdatedAt = saved.UpdatedAt
	} else {
		saved, err := s.store.GetRule(req.RuleID)
		if err != nil {
			return TestRun{}, fmt.Errorf("被测规则不存在: %w", err)
		}
		target = saved
	}

	// 组装参与匹配的规则集合：启用规则中的目标规则以被测版本替换。
	rules := make([]Rule, 0, len(data.Rules))
	for _, rule := range sortedRules(data.Rules) {
		if rule.ID == target.ID {
			rules = append(rules, target)
			continue
		}
		if rule.Enabled {
			rules = append(rules, rule)
		}
	}

	samples := selectSamples(data.Samples, req.SampleIDs)
	if len(samples) == 0 {
		return TestRun{}, fmt.Errorf("没有可运行的样本")
	}

	results, err := runEvaluation(target, rules, samples)
	if err != nil {
		return TestRun{}, err
	}

	run := TestRun{
		ID:           fmt.Sprintf("run-%d", time.Now().UnixNano()),
		RuleID:       target.ID,
		RuleVersion:  target.Version,
		Draft:        draftRun,
		RuleSnapshot: target,
		RanAt:        time.Now().Format(time.RFC3339),
		Results:      results,
	}
	for _, result := range results {
		run.Total++
		if result.Passed {
			run.Passed++
		}
		switch result.Verdict {
		case VerdictHit:
			run.Hit++
		case VerdictMiss:
			run.Miss++
		case VerdictConflict:
			run.Conflict++
		}
	}
	if err := s.store.AppendRun(run); err != nil {
		return TestRun{}, err
	}
	return run, nil
}

// selectSamples 按 ID 过滤样本；ids 为空时返回全部样本。
func selectSamples(all []Sample, ids []string) []Sample {
	if len(ids) == 0 {
		return append([]Sample(nil), all...)
	}
	wanted := make(map[string]bool, len(ids))
	for _, id := range ids {
		wanted[id] = true
	}
	out := make([]Sample, 0, len(ids))
	for _, sample := range all {
		if wanted[sample.ID] {
			out = append(out, sample)
		}
	}
	return out
}
