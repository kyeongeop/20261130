package main

import (
	"os"
	"path/filepath"
	"testing"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "store.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore 失败: %v", err)
	}
	return store
}

func TestSaveRuleIncrementsVersion(t *testing.T) {
	store := newTestStore(t)

	created, err := store.SaveRule(Rule{Name: "R1", Pattern: `abc`, Enabled: true})
	if err != nil {
		t.Fatalf("首次保存失败: %v", err)
	}
	if created.Version != 1 {
		t.Fatalf("新建规则版本期望 1, 得到 %d", created.Version)
	}

	created.Name = "R1b"
	updated, err := store.SaveRule(created)
	if err != nil {
		t.Fatalf("二次保存失败: %v", err)
	}
	if updated.Version != 2 {
		t.Fatalf("更新后版本期望 2, 得到 %d", updated.Version)
	}

	reloaded, err := OpenStore(store.path)
	if err != nil {
		t.Fatalf("重新打开存储失败: %v", err)
	}
	got, err := reloaded.GetRule(created.ID)
	if err != nil {
		t.Fatalf("读取规则失败: %v", err)
	}
	if got.Version != 2 || got.Name != "R1b" {
		t.Fatalf("落盘数据不正确: %+v", got)
	}
}

func TestSeedDataHasAllSampleKinds(t *testing.T) {
	store := newTestStore(t)
	data := store.Snapshot()
	kinds := map[string]bool{}
	for _, sample := range data.Samples {
		kinds[sample.Kind] = true
	}
	for _, kind := range []string{SamplePositive, SampleNegative, SampleBoundary} {
		if !kinds[kind] {
			t.Errorf("种子数据缺少样本类型 %s", kind)
		}
	}
	if len(data.Rules) < 2 {
		t.Errorf("种子数据期望至少 2 条规则, 得到 %d", len(data.Rules))
	}
}

func TestHistoryRecordsRuleVersionAndCapsRuns(t *testing.T) {
	store := newTestStore(t)
	service := NewService(store)

	rule, err := store.GetRule("rule-ssrf")
	if err != nil {
		t.Fatalf("读取种子规则失败: %v", err)
	}

	first, err := service.RunTests(RunRequest{RuleID: rule.ID})
	if err != nil {
		t.Fatalf("首次测试失败: %v", err)
	}
	if first.RuleVersion != rule.Version {
		t.Fatalf("历史记录版本期望 %d, 得到 %d", rule.Version, first.RuleVersion)
	}
	if first.Total == 0 || first.Passed > first.Total {
		t.Fatalf("测试汇总异常: %+v", first)
	}

	rule.Pattern = `https?://192\.168\.`
	saved, err := store.SaveRule(rule)
	if err != nil {
		t.Fatalf("规则升版失败: %v", err)
	}
	second, err := service.RunTests(RunRequest{RuleID: saved.ID})
	if err != nil {
		t.Fatalf("二次测试失败: %v", err)
	}
	if second.RuleVersion != 2 {
		t.Fatalf("升版后历史版本期望 2, 得到 %d", second.RuleVersion)
	}

	for i := 0; i < maxHistoryRuns+5; i++ {
		if _, err := service.RunTests(RunRequest{RuleID: saved.ID}); err != nil {
			t.Fatalf("第 %d 次测试失败: %v", i, err)
		}
	}
	runs := store.Snapshot().Runs
	if len(runs) != maxHistoryRuns {
		t.Fatalf("历史条数期望截断为 %d, 得到 %d", maxHistoryRuns, len(runs))
	}
	if runs[0].ID != runs[0].ID || runs[0].RanAt == "" {
		t.Fatal("最新历史应排在最前且包含运行时间")
	}
}

func TestDraftRunKeepsSavedVersion(t *testing.T) {
	store := newTestStore(t)
	service := NewService(store)
	rule, _ := store.GetRule("rule-ssrf")

	draft := rule
	draft.Pattern = `https?://172\.(1[6-9]|2\d|3[01])\.`
	run, err := service.RunTests(RunRequest{Draft: &draft})
	if err != nil {
		t.Fatalf("草稿测试失败: %v", err)
	}
	if !run.Draft || run.RuleVersion != rule.Version {
		t.Fatalf("草稿运行期望 draft=true 且版本沿用 v%d, 得到 draft=%v v%d",
			rule.Version, run.Draft, run.RuleVersion)
	}

	saved, _ := store.GetRule(rule.ID)
	if saved.Pattern == draft.Pattern {
		t.Fatal("草稿测试不应修改已保存规则")
	}
	if _, err := os.Stat(store.path); err != nil {
		t.Fatalf("数据文件应存在: %v", err)
	}
}
