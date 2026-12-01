package desensitize

import "sort"

type transformResult struct {
	Data         any
	Replacements []ActionReport
	Masks        []ActionReport
	Exceptions   []ExceptionReport
}

func sanitizeData(policy *compiledPolicy, data any) (transformResult, error) {
	work := cloneJSON(data)
	exceptions := evaluateExceptions(policy, work)
	result := transformResult{Data: work}

	for _, replacement := range policy.fieldReplacements {
		paths := map[string]bool{}
		count := 0
		for _, pattern := range replacement.paths {
			newRoot, changed, err := transformPath(work, pattern, func(path string, value any) (any, bool) {
				if exceptions.isProtected(path) {
					return value, false
				}
				if equalJSON(value, replacement.rule.Replacement) {
					return value, false
				}
				paths[path] = true
				return cloneJSON(replacement.rule.Replacement), true
			})
			if err != nil {
				return result, err
			}
			work = newRoot
			count += changed
		}
		if count > 0 {
			result.Replacements = append(result.Replacements, ActionReport{
				RuleID: replacement.rule.ID,
				Paths:  sortedKeys(paths),
				Count:  count,
			})
		}
	}

	for _, mask := range policy.tokenMasks {
		paths := map[string]bool{}
		count := 0
		maskOne := func(path string, value any) (any, bool) {
			text, ok := value.(string)
			if !ok || exceptions.isProtected(path) {
				return value, false
			}
			masked, maskedCount := maskString(text, mask, path, exceptions)
			if maskedCount == 0 {
				return value, false
			}
			paths[path] = true
			count += maskedCount
			return masked, true
		}
		if len(mask.paths) == 0 {
			newRoot, _ := walkStrings(work, "$", func(path, value string) (string, bool) {
				replacement, changed := maskOne(path, value)
				if !changed {
					return value, false
				}
				return replacement.(string), true
			})
			work = newRoot
		} else {
			for _, pattern := range mask.paths {
				newRoot, _, err := transformPath(work, pattern, maskOne)
				if err != nil {
					return result, err
				}
				work = newRoot
			}
		}
		if count > 0 {
			result.Masks = append(result.Masks, ActionReport{
				RuleID: mask.rule.ID,
				Paths:  sortedKeys(paths),
				Count:  count,
			})
		}
	}

	result.Data = work
	result.Exceptions = exceptions.reports()
	return result, nil
}

func sortedKeys(values map[string]bool) []string {
	out := make([]string, 0, len(values))
	for value := range values {
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}
