package desensitize

import (
	"regexp"
	"sort"
)

type activeException struct {
	id          string
	reason      string
	scope       string
	protected   map[string]bool
	matchByPath map[string]*regexp.Regexp
	globalMatch *regexp.Regexp
	paths       map[string]bool
	count       int
	applied     bool
}

type exceptionSet struct {
	items []*activeException
}

func evaluateExceptions(policy *compiledPolicy, original any) *exceptionSet {
	set := &exceptionSet{}
	for _, exception := range policy.exceptions {
		if !conditionsMatch(exception.when, original) {
			continue
		}
		active := &activeException{
			id:          exception.rule.ID,
			reason:      exception.rule.Reason,
			scope:       exception.scope,
			protected:   map[string]bool{},
			matchByPath: map[string]*regexp.Regexp{},
			paths:       map[string]bool{},
		}
		if len(exception.paths) == 0 {
			if exception.pattern != nil {
				active.globalMatch = exception.pattern
			}
			set.items = append(set.items, active)
			continue
		}
		for _, pattern := range exception.paths {
			values, err := collectPath(original, pattern)
			if err != nil {
				continue
			}
			for _, item := range values {
				if exception.scope == "match" {
					active.matchByPath[item.path] = exception.pattern
					continue
				}
				if exception.pattern != nil {
					text, ok := item.value.(string)
					if !ok || !exception.pattern.MatchString(text) {
						continue
					}
				}
				if exception.rule.Equals != nil && !equalJSON(item.value, exception.rule.Equals) {
					continue
				}
				active.protected[item.path] = true
				active.paths[item.path] = true
				active.applied = true
			}
		}
		if active.applied || len(active.matchByPath) > 0 || active.globalMatch != nil {
			set.items = append(set.items, active)
		}
	}
	return set
}

func (set *exceptionSet) isProtected(path string) bool {
	for _, item := range set.items {
		if item.scope != "field" {
			continue
		}
		for base := range item.protected {
			if isWithinPath(path, base) || isWithinPath(base, path) {
				item.paths[path] = true
				item.count++
				item.applied = true
				return true
			}
		}
	}
	return false
}

func (set *exceptionSet) spanProtected(path, text string, start, end int) bool {
	for _, item := range set.items {
		if item.scope != "match" {
			continue
		}
		patterns := []*regexp.Regexp{}
		if item.globalMatch != nil {
			patterns = append(patterns, item.globalMatch)
		}
		for base, re := range item.matchByPath {
			if isWithinPath(path, base) {
				patterns = append(patterns, re)
			}
		}
		for _, re := range patterns {
			for _, span := range re.FindAllStringIndex(text, -1) {
				if start < span[1] && end > span[0] {
					item.paths[path] = true
					item.count++
					item.applied = true
					return true
				}
			}
		}
	}
	return false
}

func (set *exceptionSet) protectedSpans(path, text string) [][2]int {
	var spans [][2]int
	for _, item := range set.items {
		if item.scope != "match" {
			continue
		}
		patterns := []*regexp.Regexp{}
		if item.globalMatch != nil {
			patterns = append(patterns, item.globalMatch)
		}
		for base, re := range item.matchByPath {
			if isWithinPath(path, base) {
				patterns = append(patterns, re)
			}
		}
		for _, re := range patterns {
			for _, span := range re.FindAllStringIndex(text, -1) {
				spans = append(spans, [2]int{span[0], span[1]})
				item.paths[path] = true
				item.count++
				item.applied = true
			}
		}
	}
	sort.Slice(spans, func(i, j int) bool {
		if spans[i][0] == spans[j][0] {
			return spans[i][1] < spans[j][1]
		}
		return spans[i][0] < spans[j][0]
	})
	merged := spans[:0]
	for _, span := range spans {
		if len(merged) == 0 || span[0] > merged[len(merged)-1][1] {
			merged = append(merged, span)
			continue
		}
		if span[1] > merged[len(merged)-1][1] {
			merged[len(merged)-1][1] = span[1]
		}
	}
	return merged
}

func (set *exceptionSet) reports() []ExceptionReport {
	out := make([]ExceptionReport, 0, len(set.items))
	for _, item := range set.items {
		if !item.applied {
			continue
		}
		paths := make([]string, 0, len(item.paths))
		for path := range item.paths {
			paths = append(paths, path)
		}
		sort.Strings(paths)
		out = append(out, ExceptionReport{
			ID:     item.id,
			Reason: item.reason,
			Paths:  paths,
			Count:  item.count,
		})
	}
	return out
}

func conditionsMatch(conditions []compiledCondition, root any) bool {
	for _, condition := range conditions {
		if !conditionMatches(condition, root) {
			return false
		}
	}
	return true
}

func conditionMatches(condition compiledCondition, root any) bool {
	values, err := collectPath(root, condition.paths[0])
	if err != nil {
		return false
	}
	op := defaultOp(condition.rule.Op)
	expected := condition.rule.Value
	if expected == nil && condition.rule.Equals != nil {
		expected = condition.rule.Equals
	}
	if condition.rule.Regex != "" {
		op = "regex"
		expected = condition.rule.Regex
	}
	if condition.rule.Contains != "" {
		op = "contains"
		expected = condition.rule.Contains
	}
	if len(values) == 0 {
		return op == "not_exists"
	}
	for _, item := range values {
		if evaluateMatcher(op, item.value, expected, condition.regex) {
			return true
		}
	}
	return false
}
