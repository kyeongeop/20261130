package desensitize

import (
	"fmt"
	"regexp"
	"strings"
)

type compiledPolicy struct {
	fieldReplacements []compiledFieldReplacement
	tokenMasks        []compiledTokenMask
	exceptions        []compiledException
}

type compiledFieldReplacement struct {
	rule  FieldReplacement
	paths []string
}

type compiledTokenMask struct {
	rule       TokenMask
	paths      []string
	patterns   []maskPattern
	wholeField bool
}

type maskPattern struct {
	re    *regexp.Regexp
	group int
}

type compiledException struct {
	rule    ContextException
	paths   []string
	scope   string
	pattern *regexp.Regexp
	when    []compiledCondition
}

type compiledCondition struct {
	rule  Condition
	paths []string
	regex *regexp.Regexp
}

func compilePolicy(policy Policy) (*compiledPolicy, error) {
	out := &compiledPolicy{}
	for index, rule := range policy.FieldReplacements {
		paths := allPaths(rule.Path, rule.Field, rule.Paths, rule.Fields)
		if len(paths) == 0 {
			return nil, fmt.Errorf("%w: field replacement %d has no path", ErrInvalidPolicy, index+1)
		}
		if rule.Replacement == nil && rule.Value != nil {
			rule.Replacement = rule.Value
		}
		for _, path := range paths {
			if _, err := parsePath(path); err != nil {
				return nil, fmt.Errorf("%w: field replacement %s: %v", ErrInvalidPolicy, pathLabel(rule.ID, index), err)
			}
		}
		out.fieldReplacements = append(out.fieldReplacements, compiledFieldReplacement{rule: rule, paths: paths})
	}

	for index, rule := range policy.TokenMasks {
		compiled := compiledTokenMask{
			rule:  rule,
			paths: allPaths(rule.Path, rule.Field, rule.Paths, rule.Fields),
		}
		if compiled.rule.Pattern == "" {
			compiled.rule.Pattern = rule.Regex
		}
		if rule.KeepPrefix < 0 || rule.KeepSuffix < 0 {
			return nil, fmt.Errorf("%w: token mask %s has negative keep length", ErrInvalidPolicy, pathLabel(rule.ID, index))
		}
		for _, path := range compiled.paths {
			if _, err := parsePath(path); err != nil {
				return nil, fmt.Errorf("%w: token mask %s: %v", ErrInvalidPolicy, pathLabel(rule.ID, index), err)
			}
		}
		switch {
		case compiled.rule.Pattern != "":
			pattern, err := compileMaskPattern(compiled.rule.Pattern, rule.Group)
			if err != nil {
				return nil, fmt.Errorf("%w: token mask %s: %v", ErrInvalidPolicy, pathLabel(rule.ID, index), err)
			}
			compiled.patterns = []maskPattern{pattern}
		case len(compiled.paths) > 0:
			compiled.wholeField = true
		default:
			compiled.patterns = defaultMaskPatterns()
		}
		out.tokenMasks = append(out.tokenMasks, compiled)
	}

	for index, rule := range policy.ContextExceptions {
		compiled := compiledException{
			rule:  rule,
			paths: allPaths(rule.Path, rule.Field, rule.Paths, rule.Fields),
			scope: strings.ToLower(strings.TrimSpace(rule.Scope)),
		}
		if compiled.rule.Pattern == "" {
			compiled.rule.Pattern = rule.Regex
		}
		if compiled.scope == "" {
			compiled.scope = "field"
		}
		if compiled.scope != "field" && compiled.scope != "match" {
			return nil, fmt.Errorf("%w: context exception %s has unknown scope %q", ErrInvalidPolicy, pathLabel(rule.ID, index), rule.Scope)
		}
		if compiled.scope == "match" && compiled.rule.Pattern == "" {
			return nil, fmt.Errorf("%w: context exception %s needs a pattern for match scope", ErrInvalidPolicy, pathLabel(rule.ID, index))
		}
		if compiled.rule.Pattern != "" {
			pattern, err := regexp.Compile(compiled.rule.Pattern)
			if err != nil {
				return nil, fmt.Errorf("%w: context exception %s: %v", ErrInvalidPolicy, pathLabel(rule.ID, index), err)
			}
			compiled.pattern = pattern
		}
		if len(compiled.paths) == 0 && compiled.pattern == nil {
			return nil, fmt.Errorf("%w: context exception %s has neither path nor pattern", ErrInvalidPolicy, pathLabel(rule.ID, index))
		}
		if len(compiled.paths) == 0 && compiled.scope == "field" {
			return nil, fmt.Errorf("%w: context exception %s needs a path for field scope", ErrInvalidPolicy, pathLabel(rule.ID, index))
		}
		for _, path := range compiled.paths {
			if _, err := parsePath(path); err != nil {
				return nil, fmt.Errorf("%w: context exception %s: %v", ErrInvalidPolicy, pathLabel(rule.ID, index), err)
			}
		}
		for conditionIndex, condition := range rule.When {
			compiledCondition, err := compileCondition(condition)
			if err != nil {
				return nil, fmt.Errorf("%w: context exception %s condition %d: %v", ErrInvalidPolicy, pathLabel(rule.ID, index), conditionIndex+1, err)
			}
			compiled.when = append(compiled.when, compiledCondition)
		}
		out.exceptions = append(out.exceptions, compiled)
	}
	return out, nil
}

func compileMaskPattern(pattern string, group int) (maskPattern, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return maskPattern{}, err
	}
	if group < 0 || group > re.NumSubexp() {
		return maskPattern{}, fmt.Errorf("capture group %d does not exist", group)
	}
	if group == 0 && re.NumSubexp() == 1 {
		group = 1
	}
	return maskPattern{re: re, group: group}, nil
}

func compileCondition(condition Condition) (compiledCondition, error) {
	path := strings.TrimSpace(condition.Path)
	if path == "" {
		path = strings.TrimSpace(condition.Field)
	}
	if path == "" {
		return compiledCondition{}, fmt.Errorf("condition has no path")
	}
	if _, err := parsePath(path); err != nil {
		return compiledCondition{}, err
	}
	out := compiledCondition{rule: condition, paths: []string{path}}
	if condition.Value == nil && condition.Equals != nil {
		out.rule.Value = condition.Equals
	}
	if condition.Regex == "" && condition.Contains == "" && !knownOp(defaultOp(condition.Op)) {
		return compiledCondition{}, fmt.Errorf("unknown condition op %q", condition.Op)
	}
	pattern := condition.Regex
	if pattern == "" && strings.EqualFold(defaultOp(condition.Op), "regex") {
		if text, ok := condition.Value.(string); ok {
			pattern = text
		}
	}
	if pattern != "" {
		re, err := regexp.Compile(pattern)
		if err != nil {
			return compiledCondition{}, err
		}
		out.regex = re
	}
	return out, nil
}

func defaultMaskPatterns() []maskPattern {
	patterns := []string{
		`(?i)\bBearer\s+([A-Za-z0-9._~+/=-]{8,})`,
		`(?i)\bBasic\s+([A-Za-z0-9+/=]{8,})`,
		`(?i)\b(?:token|api[_-]?key|apikey|secret|password|passwd)\s*[:=]\s*["']?([A-Za-z0-9._~+/=-]{6,})`,
		`\b(eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,})\b`,
		`\b(AKIA[0-9A-Z]{16})\b`,
		`\b(gh[pousr]_[A-Za-z0-9]{20,})\b`,
		`\b(sk-[A-Za-z0-9]{20,})\b`,
	}
	out := make([]maskPattern, 0, len(patterns))
	for _, pattern := range patterns {
		re := regexp.MustCompile(pattern)
		out = append(out, maskPattern{re: re, group: 1})
	}
	return out
}

func allPaths(path, field string, paths, fields []string) []string {
	out := make([]string, 0, len(paths)+len(fields)+2)
	if strings.TrimSpace(path) != "" {
		out = append(out, path)
	}
	if strings.TrimSpace(field) != "" {
		out = append(out, field)
	}
	for _, item := range paths {
		if strings.TrimSpace(item) != "" {
			out = append(out, item)
		}
	}
	for _, item := range fields {
		if strings.TrimSpace(item) != "" {
			out = append(out, item)
		}
	}
	return out
}

func pathLabel(id string, index int) string {
	if id != "" {
		return id
	}
	return fmt.Sprintf("#%d", index+1)
}

func defaultOp(op string) string {
	op = strings.ToLower(strings.TrimSpace(op))
	if op == "" {
		return "equals"
	}
	return op
}
