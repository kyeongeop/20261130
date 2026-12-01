package desensitize

import "strings"

func maskString(value string, mask compiledTokenMask, path string, exceptions *exceptionSet) (string, int) {
	if mask.wholeField {
		protected := exceptions.protectedSpans(path, value)
		if len(protected) == 0 {
			masked := maskToken(value, mask.rule)
			if masked == value {
				return value, 0
			}
			return masked, 1
		}
		var builder strings.Builder
		builder.Grow(len(value))
		cursor := 0
		total := 0
		for _, span := range protected {
			if span[0] > cursor {
				part := maskToken(value[cursor:span[0]], mask.rule)
				builder.WriteString(part)
				if part != value[cursor:span[0]] {
					total++
				}
			}
			builder.WriteString(value[span[0]:span[1]])
			cursor = span[1]
		}
		if cursor < len(value) {
			part := maskToken(value[cursor:], mask.rule)
			builder.WriteString(part)
			if part != value[cursor:] {
				total++
			}
		}
		if total == 0 {
			return value, 0
		}
		return builder.String(), total
	}

	total := 0
	for _, pattern := range mask.patterns {
		var builder strings.Builder
		builder.Grow(len(value))
		cursor := 0
		changed := false
		for _, match := range pattern.re.FindAllStringSubmatchIndex(value, -1) {
			start, end := matchIndexes(match, pattern.group)
			if start < 0 || end <= start {
				continue
			}
			if exceptions.spanProtected(path, value, start, end) {
				continue
			}
			masked := maskToken(value[start:end], mask.rule)
			if masked == value[start:end] {
				continue
			}
			builder.WriteString(value[cursor:start])
			builder.WriteString(masked)
			cursor = end
			changed = true
			total++
		}
		if changed {
			builder.WriteString(value[cursor:])
			value = builder.String()
		}
	}
	return value, total
}

func matchIndexes(match []int, group int) (int, int) {
	offset := group * 2
	if offset+1 >= len(match) {
		return -1, -1
	}
	return match[offset], match[offset+1]
}

func maskToken(token string, rule TokenMask) string {
	runes := []rune(token)
	if len(runes) == 0 {
		return token
	}
	maskRune := rune('*')
	if rule.MaskChar != "" {
		for _, r := range rule.MaskChar {
			maskRune = r
			break
		}
	}
	prefix := rule.KeepPrefix
	suffix := rule.KeepSuffix
	if prefix < 0 {
		prefix = 0
	}
	if suffix < 0 {
		suffix = 0
	}
	if prefix+suffix >= len(runes) {
		if rule.Replacement != "" {
			return rule.Replacement
		}
		return strings.Repeat(string(maskRune), len(runes))
	}
	middleLen := len(runes) - prefix - suffix
	var middle string
	if rule.Replacement != "" {
		middle = rule.Replacement
	} else {
		middle = strings.Repeat(string(maskRune), middleLen)
	}
	return string(runes[:prefix]) + middle + string(runes[len(runes)-suffix:])
}
