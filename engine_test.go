package main

import "testing"

func testRules() []Rule {
	return []Rule{
		{ID: "rule-ssrf", Name: "SSRF", Pattern: `https?://(127\.0\.0\.1|10\.|192\.168\.)`, Enabled: true, Version: 1},
		{ID: "rule-localhost", Name: "localhost", Pattern: `https?://localhost\b`, Enabled: true, Version: 1},
	}
}

func findResult(results []SampleResult, sampleID string) SampleResult {
	for _, result := range results {
		if result.SampleID == sampleID {
			return result
		}
	}
	return SampleResult{}
}

func TestRunEvaluationHitMissConflict(t *testing.T) {
	rules := testRules()
	target := rules[0]
	samples := []Sample{
		{ID: "pos", Kind: SamplePositive, Input: "curl http://192.168.1.1/admin"},
		{ID: "neg-ok", Kind: SampleNegative, Input: "curl https://example.com"},
		{ID: "neg-hit", Kind: SampleNegative, Input: "curl http://10.0.0.1"},
		{ID: "neg-other", Kind: SampleNegative, Input: "open http://localhost:9000"},
		{ID: "bnd-ok", Kind: SampleBoundary, Input: "http://127.0.0.1:80"},
		{ID: "bnd-miss", Kind: SampleBoundary, Input: "http://172.16.0.1"},
	}

	results, err := runEvaluation(target, rules, samples)
	if err != nil {
		t.Fatalf("runEvaluation 返回错误: %v", err)
	}

	cases := []struct {
		id      string
		verdict string
		passed  bool
	}{
		{"pos", VerdictHit, true},
		{"neg-ok", VerdictHit, true},
		{"neg-hit", VerdictMiss, false},
		{"neg-other", VerdictConflict, false},
		{"bnd-ok", VerdictHit, true},
		{"bnd-miss", VerdictMiss, false},
	}
	for _, tc := range cases {
		got := findResult(results, tc.id)
		if got.Verdict != tc.verdict || got.Passed != tc.passed {
			t.Errorf("样本 %s 得到 verdict=%s passed=%v, 期望 %s/%v (reason=%s)",
				tc.id, got.Verdict, got.Passed, tc.verdict, tc.passed, got.Reason)
		}
	}
}

func TestPositiveSampleConflictOnOverlap(t *testing.T) {
	rules := []Rule{
		{ID: "a", Pattern: `http://`, Version: 1},
		{ID: "b", Pattern: `example`, Version: 1},
	}
	samples := []Sample{{ID: "p", Kind: SamplePositive, Input: "http://example.com"}}

	results, err := runEvaluation(rules[0], rules, samples)
	if err != nil {
		t.Fatalf("runEvaluation 返回错误: %v", err)
	}
	if results[0].Verdict != VerdictConflict {
		t.Fatalf("重叠规则下正向样本期望 conflict, 得到 %s", results[0].Verdict)
	}
	if len(results[0].MatchedRule) != 2 {
		t.Fatalf("期望命中 2 条规则, 得到 %v", results[0].MatchedRule)
	}
}

func TestInvalidPatternRejected(t *testing.T) {
	rules := []Rule{{ID: "bad", Pattern: `(`}}
	_, err := runEvaluation(rules[0], rules, []Sample{{ID: "s", Kind: SamplePositive, Input: "x"}})
	if err == nil {
		t.Fatal("非法正则期望返回错误, 得到 nil")
	}
}
