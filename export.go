package desensitize

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Export sanitizes samples and verifies each sample's detection rule before
// and after desensitization. The returned report is always usable when the
// policy itself is valid, even if verification fails with ErrSemanticChanged.
func Export(policy Policy, samples []Sample, rules []Rule) (*Result, error) {
	compiled, err := compilePolicy(policy)
	if err != nil {
		return nil, err
	}
	if len(samples) == 0 {
		return nil, fmt.Errorf("no samples to export")
	}
	report := &Report{
		Version:     Version,
		Status:      StatusPassed,
		GeneratedAt: time.Now().UTC().Format(time.RFC3339Nano),
		Samples:     make([]SampleReport, 0, len(samples)),
	}
	result := &Result{Report: report}
	ruleByID := make(map[string]Rule, len(rules))
	for _, rule := range rules {
		ruleByID[rule.ID] = rule
	}

	for index, sample := range samples {
		sampleID := sample.ID
		if sampleID == "" {
			sampleID = fmt.Sprintf("sample-%d", index+1)
		}
		inputData, normalizeErr := normalizeJSONValue(sample.Data)
		if normalizeErr != nil {
			return nil, fmt.Errorf("sample %s is not valid JSON: %w", sampleID, normalizeErr)
		}
		transformed, transformErr := sanitizeData(compiled, inputData)
		sampleReport := SampleReport{
			ID:                sampleID,
			Status:            StatusPassed,
			FieldReplacements: transformed.Replacements,
			TokenMasks:        transformed.Masks,
			ContextExceptions: transformed.Exceptions,
		}
		report.Summary.FieldReplacements += actionCount(transformed.Replacements)
		report.Summary.TokensMasked += actionCount(transformed.Masks)
		report.Summary.ExceptionsApplied += exceptionCount(transformed.Exceptions)

		if transformErr != nil {
			sampleReport.Status = StatusFailed
			sampleReport.Message = "脱敏失败: " + transformErr.Error()
			sampleReport.SemanticsChanged = true
			report.Summary.SemanticChanges++
			report.Summary.Failed++
			report.Samples = append(report.Samples, sampleReport)
			continue
		}

		result.Samples = append(result.Samples, SanitizedSample{
			ID:       sampleID,
			RuleID:   sample.RuleID,
			Expected: sample.Expected,
			Data:     transformed.Data,
		})

		rule, hasRule, ruleErr := selectRule(sample, rules, ruleByID)
		if ruleErr != nil {
			sampleReport.Status = StatusFailed
			sampleReport.Message = "无法验证语义: " + ruleErr.Error()
			sampleReport.SemanticsChanged = true
			report.Summary.SemanticChanges++
			report.Summary.Failed++
			report.Samples = append(report.Samples, sampleReport)
			continue
		}
		if hasRule {
			test := verifyRule(rule, sample.Expected, inputData, transformed.Data)
			sampleReport.RuleTests = append(sampleReport.RuleTests, test)
			report.Summary.RulesTested++
			if !test.Passed {
				sampleReport.Status = StatusFailed
				sampleReport.SemanticsChanged = true
				sampleReport.Message = test.Message
				report.Summary.SemanticChanges++
			}
		}
		if sampleReport.Status == StatusPassed {
			report.Summary.Passed++
		} else {
			report.Summary.Failed++
		}
		report.Samples = append(report.Samples, sampleReport)
	}

	report.Summary.Samples = len(samples)
	report.SemanticsChanged = report.Summary.SemanticChanges > 0
	if report.Summary.Failed > 0 {
		report.Status = StatusFailed
		report.Message = fmt.Sprintf("语义已变化：%d 个样本未通过规则测试", report.Summary.SemanticChanges)
		return result, fmt.Errorf("%w: %d of %d sample(s) failed verification", ErrSemanticChanged, report.Summary.Failed, len(samples))
	}
	return result, nil
}

func selectRule(sample Sample, rules []Rule, byID map[string]Rule) (Rule, bool, error) {
	if sample.RuleID != "" {
		rule, ok := byID[sample.RuleID]
		if !ok {
			return Rule{}, false, fmt.Errorf("rule %q not found", sample.RuleID)
		}
		return rule, true, nil
	}
	if len(rules) == 1 {
		return rules[0], true, nil
	}
	if sample.Expected != nil {
		return Rule{}, false, fmt.Errorf("sample has expected_match but does not identify a rule")
	}
	return Rule{}, false, nil
}

func verifyRule(rule Rule, expected *bool, before, after any) RuleTestReport {
	report := RuleTestReport{RuleID: rule.ID, Expected: expected}
	beforeMatch, beforeErr := EvaluateRule(rule, before)
	afterMatch, afterErr := EvaluateRule(rule, after)
	report.Before = beforeMatch
	report.After = afterMatch
	if beforeErr != nil {
		report.Message = "原始样本规则求值失败: " + beforeErr.Error()
		return report
	}
	if afterErr != nil {
		report.Message = "脱敏样本规则求值失败: " + afterErr.Error()
		return report
	}
	passed := beforeMatch == afterMatch
	if expected != nil {
		passed = beforeMatch == *expected && afterMatch == *expected
		if beforeMatch != *expected {
			report.Message = fmt.Sprintf("原始样本与预期不符：规则 %s 预期%s，实际%s", rule.ID, describeMatch(*expected), describeMatch(beforeMatch))
			return report
		}
	}
	report.Passed = passed
	if !passed {
		report.Message = fmt.Sprintf("语义已变化（semantic change）：规则 %s 脱敏前%s，脱敏后%s", rule.ID, describeMatch(beforeMatch), describeMatch(afterMatch))
	}
	return report
}

func describeMatch(matched bool) string {
	if matched {
		return "命中"
	}
	return "未命中"
}

func actionCount(actions []ActionReport) int {
	total := 0
	for _, action := range actions {
		total += action.Count
	}
	return total
}

func exceptionCount(exceptions []ExceptionReport) int {
	total := 0
	for _, exception := range exceptions {
		total += exception.Count
	}
	return total
}

// LoadPolicy reads a policy file. A file containing a top-level "policy"
// object is also accepted.
func LoadPolicy(path string) (Policy, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Policy{}, err
	}
	var wrapper map[string]json.RawMessage
	if err := decodeInto(data, &wrapper); err == nil {
		if raw, ok := wrapper["policy"]; ok {
			data = raw
		}
	}
	var policy Policy
	if err := decodeInto(data, &policy); err != nil {
		return Policy{}, fmt.Errorf("read policy %s: %w", path, err)
	}
	if policy.Version == 0 {
		policy.Version = Version
	}
	return policy, nil
}

// LoadRules reads an array of rules or an object containing a "rules" array.
func LoadRules(path string) ([]Rule, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var rules []Rule
	if err := decodeInto(data, &rules); err == nil {
		return rules, nil
	}
	var wrapper struct {
		Rules []Rule `json:"rules"`
	}
	if err := decodeInto(data, &wrapper); err != nil {
		return nil, fmt.Errorf("read rules %s: %w", path, err)
	}
	return wrapper.Rules, nil
}

// LoadBundle reads the canonical {rules, samples} file, a bare samples array,
// or a single bare sample object.
func LoadBundle(path string) (Bundle, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Bundle{}, err
	}
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return Bundle{}, fmt.Errorf("input %s is empty", path)
	}
	if strings.HasPrefix(trimmed, "[") {
		var samples []Sample
		if err := decodeInto(data, &samples); err != nil {
			return Bundle{}, fmt.Errorf("read samples %s: %w", path, err)
		}
		return Bundle{Version: Version, Samples: samples}, nil
	}
	var raw map[string]json.RawMessage
	if err := decodeInto(data, &raw); err != nil {
		return Bundle{}, fmt.Errorf("read bundle %s: %w", path, err)
	}
	bundle := Bundle{Version: Version}
	if versionRaw, ok := raw["version"]; ok {
		_ = decodeInto(versionRaw, &bundle.Version)
	}
	if rawSamples, ok := raw["samples"]; ok {
		if err := decodeInto(rawSamples, &bundle.Samples); err != nil {
			return Bundle{}, fmt.Errorf("read samples %s: %w", path, err)
		}
	} else {
		var sample Sample
		if err := decodeInto(data, &sample); err != nil {
			return Bundle{}, fmt.Errorf("read sample %s: %w", path, err)
		}
		bundle.Samples = []Sample{sample}
	}
	if rawRules, ok := raw["rules"]; ok {
		if err := decodeInto(rawRules, &bundle.Rules); err != nil {
			var wrapper struct {
				Rules []Rule `json:"rules"`
			}
			if wrapperErr := decodeInto(rawRules, &wrapper); wrapperErr != nil {
				return Bundle{}, fmt.Errorf("read rules %s: %w", path, err)
			}
			bundle.Rules = wrapper.Rules
		}
	}
	if rawPolicy, ok := raw["policy"]; ok {
		var policy Policy
		if err := decodeInto(rawPolicy, &policy); err != nil {
			return Bundle{}, fmt.Errorf("read policy %s: %w", path, err)
		}
		bundle.Policy = &policy
	}
	return bundle, nil
}

// ExportFiles performs the complete file-based workflow. Sanitized samples and
// the report are written even when ErrSemanticChanged is returned, so the
// policy author can inspect and correct the change.
func ExportFiles(options FileOptions) (*Result, error) {
	if options.InputPath == "" {
		return nil, fmt.Errorf("input path is required")
	}
	if options.OutputPath == "" {
		return nil, fmt.Errorf("output path is required")
	}
	bundle, err := LoadBundle(options.InputPath)
	if err != nil {
		return nil, err
	}
	policy := Policy{Version: Version}
	if bundle.Policy != nil {
		policy = *bundle.Policy
	}
	if options.PolicyPath != "" {
		policy, err = LoadPolicy(options.PolicyPath)
		if err != nil {
			return nil, err
		}
	}
	rules := bundle.Rules
	if options.RulesPath != "" {
		rules, err = LoadRules(options.RulesPath)
		if err != nil {
			return nil, err
		}
	}

	result, exportErr := Export(policy, bundle.Samples, rules)
	if result == nil {
		return nil, exportErr
	}
	result.Report.Source = options.InputPath
	result.Report.Output = options.OutputPath
	result.Report.Policy = options.PolicyPath
	if result.Report.Policy == "" && bundle.Policy != nil {
		result.Report.Policy = options.InputPath + "#policy"
	}

	reportPath := options.ReportPath
	if reportPath == "" {
		reportPath = strings.TrimSuffix(options.OutputPath, filepath.Ext(options.OutputPath)) + ".report.json"
	}
	if filepath.Clean(reportPath) == filepath.Clean(options.OutputPath) {
		return nil, fmt.Errorf("output and report paths must be different")
	}
	result.Report.Output = options.OutputPath
	outputErr := writeJSON(options.OutputPath, OutputBundle{Version: Version, Samples: result.Samples})
	reportErr := writeJSON(reportPath, result.Report)
	if outputErr != nil || reportErr != nil {
		return result, errors.Join(outputErr, reportErr)
	}
	if exportErr != nil && !errors.Is(exportErr, ErrSemanticChanged) {
		return result, exportErr
	}
	return result, exportErr
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return fmt.Errorf("chmod %s: %w", path, err)
	}
	return nil
}
