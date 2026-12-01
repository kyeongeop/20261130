package rules

import (
	"fmt"
	"strconv"
	"strings"
)

var validValueTypes = map[ValueType]bool{
	TypeString: true, TypeNumber: true, TypeBoolean: true, TypeAny: true,
}

var validActions = map[Action]bool{
	ActionMask: true, ActionHash: true, ActionRemove: true, ActionKeep: true,
}

// Validate checks every rule and the rule set as a whole. Errors block
// publishing; warnings and resolved conflicts are surfaced for the UI.
func Validate(all []Rule) *Report {
	report := &Report{Issues: []Issue{}, Conflicts: []Conflict{}}

	seenID := map[string]int{}
	parsedPath := map[string][]Segment{}

	for i := range all {
		rule := &all[i]
		rid := rule.ID
		if rid == "" {
			report.add(Issue{Severity: SeverityError, Code: "RULE_ID_EMPTY",
				Message: fmt.Sprintf("第 %d 条规则缺少 ID", i+1)})
		} else if seenID[rid] > 0 {
			report.add(Issue{RuleID: rid, Severity: SeverityError, Code: "RULE_ID_DUPLICATE",
				Message: fmt.Sprintf("规则 ID %q 重复", rid)})
		}
		seenID[rid]++

		if strings.TrimSpace(rule.Name) == "" {
			report.add(Issue{RuleID: rid, Severity: SeverityError, Code: "RULE_NAME_EMPTY",
				Message: "规则名称不能为空"})
		}

		segs, err := ParsePath(rule.FieldPath)
		if err != nil {
			report.add(Issue{RuleID: rid, Severity: SeverityError, Code: "FIELD_PATH_INVALID",
				FieldPath: rule.FieldPath, Message: "字段路径非法: " + err.Error()})
		} else {
			parsedPath[rid] = segs
		}

		if !validValueTypes[rule.ValueType] {
			report.add(Issue{RuleID: rid, Severity: SeverityError, Code: "VALUE_TYPE_INVALID",
				Message: fmt.Sprintf("值类型 %q 不支持，可选 string/number/boolean/*", rule.ValueType)})
		}

		if !validActions[rule.Action] {
			report.add(Issue{RuleID: rid, Severity: SeverityError, Code: "ACTION_INVALID",
				Message: fmt.Sprintf("脱敏动作 %q 不支持，可选 mask/hash/remove/keep", rule.Action)})
		}

		validateParams(rule, report)
		validateExceptions(rule, segs, report)

		if rule.Priority < 0 {
			report.add(Issue{RuleID: rid, Severity: SeverityError, Code: "PRIORITY_INVALID",
				Message: "优先级不能为负数（数字越小优先级越高）"})
		}
		if !rule.Enabled {
			report.add(Issue{RuleID: rid, Severity: SeverityWarning, Code: "RULE_DISABLED",
				Message: "规则已停用，不会参与脱敏"})
		}
	}

	detectConflicts(all, report)

	report.Publishable = report.Errors == 0
	return report
}

func validateParams(rule *Rule, report *Report) {
	p := rule.Params
	if p.MaskChar != "" && len([]rune(p.MaskChar)) != 1 {
		report.add(Issue{RuleID: rule.ID, Severity: SeverityError, Code: "MASK_CHAR_INVALID",
			Message: "maskChar 必须是单个字符"})
	}
	if p.KeepPrefix < 0 || p.KeepSuffix < 0 {
		report.add(Issue{RuleID: rule.ID, Severity: SeverityError, Code: "KEEP_RANGE_INVALID",
			Message: "keepPrefix/keepSuffix 不能为负数"})
	}
	if rule.Action != ActionMask && (p.KeepPrefix != 0 || p.KeepSuffix != 0 || p.MaskChar != "") {
		report.add(Issue{RuleID: rule.ID, Severity: SeverityWarning, Code: "PARAMS_IGNORED",
			Message: fmt.Sprintf("动作 %s 不会使用 mask 参数，配置将被忽略", rule.Action)})
	}
}

func validateExceptions(rule *Rule, segs []Segment, report *Report) {
	for idx, ex := range rule.Exceptions {
		if strings.TrimSpace(ex.ContextPath) == "" {
			report.add(Issue{RuleID: rule.ID, Severity: SeverityError, Code: "EXCEPTION_PATH_EMPTY",
				Message: fmt.Sprintf("第 %d 条例外的上下文字段路径为空", idx+1)})
			continue
		}
		exSegs, err := ParsePath(ex.ContextPath)
		if err != nil {
			report.add(Issue{RuleID: rule.ID, Severity: SeverityError, Code: "EXCEPTION_PATH_INVALID",
				FieldPath: ex.ContextPath, Message: "例外上下文字段路径非法: " + err.Error()})
			continue
		}
		if len(ex.Values) == 0 {
			report.add(Issue{RuleID: rule.ID, Severity: SeverityError, Code: "EXCEPTION_VALUES_EMPTY",
				Message: fmt.Sprintf("例外 %q 至少需要一个触发值", ex.ContextPath)})
		}
		if segs != nil && canonical(exSegs) == canonical(segs) {
			report.add(Issue{RuleID: rule.ID, Severity: SeverityError, Code: "EXCEPTION_PATH_SELF",
				Message: "例外上下文字段不能与规则自身字段路径相同"})
		}
	}
}

func detectConflicts(all []Rule, report *Report) {
	groups := map[string][]Rule{}
	dupKey := map[string]string{}
	for _, rule := range all {
		segs, err := ParsePath(rule.FieldPath)
		if err != nil {
			continue
		}
		key := string(rule.ValueType) + "|" + canonical(segs)
		groups[key] = append(groups[key], rule)
		sig := key + "|" + string(rule.Action)
		if first, ok := dupKey[sig]; ok && first != rule.ID {
			report.add(Issue{RuleID: rule.ID, RuleIDs: []string{first, rule.ID},
				Severity: SeverityWarning, Code: "RULE_REDUNDANT",
				Message: fmt.Sprintf("与规则 %q 的字段路径、值类型和动作完全相同，存在冗余", first)})
		} else {
			dupKey[sig] = rule.ID
		}
	}

	for key, group := range groups {
		if len(group) < 2 {
			continue
		}
		priorities := map[int]bool{}
		ids := make([]string, 0, len(group))
		path := strings.SplitN(key, "|", 2)[1]
		enabledCount := 0
		for _, rule := range group {
			ids = append(ids, rule.ID)
			if rule.Enabled {
				enabledCount++
				priorities[rule.Priority] = true
			}
		}
		resolved := enabledCount == 0 || len(priorities) == enabledCount
		conflict := Conflict{FieldPath: path, RuleIDs: ids, Resolved: resolved}
		if resolved {
			if enabledCount == 0 {
				conflict.Detail = "多条规则命中同一字段，但均已停用"
			} else {
				conflict.Detail = "多条规则命中同一字段，已按优先级确定执行顺序"
			}
			report.add(Issue{RuleIDs: ids, Severity: SeverityWarning, Code: "RULE_CONFLICT_RESOLVED",
				FieldPath: path, Message: conflict.Detail})
		} else {
			conflict.Detail = "启用规则存在相同优先级，执行顺序不确定，必须调整后才能发布"
			report.add(Issue{RuleIDs: ids, Severity: SeverityError, Code: "PRIORITY_AMBIGUOUS",
				FieldPath: path, Message: conflict.Detail})
		}
		report.Conflicts = append(report.Conflicts, conflict)
	}
}

func canonical(segs []Segment) string {
	parts := make([]string, 0, len(segs))
	for _, seg := range segs {
		switch {
		case seg.Wildcard:
			parts = append(parts, "*")
		case seg.Name != "":
			parts = append(parts, seg.Name)
		default:
			parts = append(parts, "["+strconv.Itoa(seg.Index)+"]")
		}
	}
	return strings.Join(parts, ".")
}

func (r *Report) add(issue Issue) {
	r.Issues = append(r.Issues, issue)
	if issue.Severity == SeverityError {
		r.Errors++
	} else {
		r.Warnings++
	}
}
