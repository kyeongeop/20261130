package redaction

// Match identifies the rule and source responsible for one replacement.
type Match struct {
	RuleID string `json:"rule_id"`
	Source string `json:"source"`
}

// Result contains the redacted log line and every rule that matched it.
type Result struct {
	Output  string  `json:"output"`
	Matches []Match `json:"matches"`
}

// Redact applies rules in configuration order to key/value pairs in a log line.
func (set RuleSet) Redact(input string) Result {
	output := input
	matches := make([]Match, 0)

	for _, rule := range set.Rules {
		for _, key := range rule.Keys {
			var count int
			output, count = redactKey(output, key, rule)
			for i := 0; i < count; i++ {
				matches = append(matches, Match{RuleID: rule.ID, Source: rule.Source})
			}
		}
	}

	return Result{Output: output, Matches: matches}
}

type replacementSpan struct {
	start       int
	end         int
	replacement string
}

func redactKey(text, key string, rule Rule) (string, int) {
	spans := make([]replacementSpan, 0, 1)

	search := 0
	for search < len(text) {
		offset := indexFold(text[search:], key)
		if offset < 0 {
			break
		}

		keyStart := search + offset
		keyEnd := keyStart + len(key)
		if !leftBoundary(text, keyStart) || !rightBoundary(text, keyEnd) {
			search = keyStart + 1
			continue
		}

		afterKey := keyEnd
		if afterKey < len(text) && isQuote(text[afterKey]) {
			if keyStart == 0 || text[keyStart-1] != text[afterKey] {
				search = keyEnd
				continue
			}
			afterKey++
		}

		afterKey = skipHorizontal(text, afterKey)
		if afterKey >= len(text) || (text[afterKey] != ':' && text[afterKey] != '=') {
			search = keyEnd
			continue
		}
		afterKey = skipHorizontal(text, afterKey+1)

		span, value, ok := findValue(text, afterKey, rule.Replacement, rule.TakeRest)
		if !ok {
			search = keyEnd
			continue
		}
		if isSkippedValue(value, rule.SkipValues) {
			search = span.end
			continue
		}

		spans = append(spans, span)
		search = span.end
	}

	if len(spans) == 0 {
		return text, 0
	}

	out := make([]byte, 0, len(text)+len(spans)*len(rule.Replacement))
	cursor := 0
	for _, span := range spans {
		out = append(out, text[cursor:span.start]...)
		out = append(out, span.replacement...)
		cursor = span.end
	}
	out = append(out, text[cursor:]...)
	return string(out), len(spans)
}

func findValue(text string, start int, marker string, takeRest bool) (replacementSpan, string, bool) {
	if start >= len(text) {
		return replacementSpan{}, "", false
	}

	if isQuote(text[start]) {
		quote := text[start]
		escaped := false
		for end := start + 1; end < len(text); end++ {
			if escaped {
				escaped = false
				continue
			}
			if text[end] == '\\' {
				escaped = true
				continue
			}
			if text[end] == quote {
				value := text[start+1 : end]
				return replacementSpan{
					start:       start,
					end:         end + 1,
					replacement: string(quote) + marker + string(quote),
				}, value, true
			}
		}
		return replacementSpan{}, "", false
	}

	end := start
	for end < len(text) && !isValueDelimiter(text[end], takeRest) {
		end++
	}
	if end == start {
		return replacementSpan{}, "", false
	}
	return replacementSpan{
		start:       start,
		end:         end,
		replacement: marker,
	}, text[start:end], true
}

func indexFold(text, key string) int {
	if len(key) == 0 || len(key) > len(text) {
		return -1
	}
	for start := 0; start+len(key) <= len(text); start++ {
		match := true
		for i := 0; i < len(key); i++ {
			if lowerASCII(text[start+i]) != lowerASCII(key[i]) {
				match = false
				break
			}
		}
		if match {
			return start
		}
	}
	return -1
}

func lowerASCII(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

func leftBoundary(text string, index int) bool {
	if index == 0 {
		return true
	}
	return !isIdentifierByte(text[index-1])
}

func rightBoundary(text string, index int) bool {
	if index >= len(text) {
		return true
	}
	return !isIdentifierByte(text[index])
}

func isIdentifierByte(b byte) bool {
	return b >= 'a' && b <= 'z' ||
		b >= 'A' && b <= 'Z' ||
		b >= '0' && b <= '9' ||
		b == '_'
}

func isQuote(b byte) bool {
	return b == '"' || b == '\''
}

func skipHorizontal(text string, index int) int {
	for index < len(text) && (text[index] == ' ' || text[index] == '\t') {
		index++
	}
	return index
}

func isValueDelimiter(b byte, takeRest bool) bool {
	if takeRest {
		return b == '\r' || b == '\n' || b == ',' || b == ';' ||
			b == '}' || b == ']' || b == '&' || b == '#'
	}
	return b == ' ' || b == '\t' || b == '\r' || b == '\n' ||
		b == ',' || b == ';' || b == '}' || b == ']' || b == '&' ||
		b == '#'
}

func isSkippedValue(value string, skipValues []string) bool {
	if value == "" {
		return true
	}
	for _, skipped := range skipValues {
		if equalFoldASCII(value, skipped) {
			return true
		}
	}
	return false
}

func equalFoldASCII(left, right string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := 0; i < len(left); i++ {
		if lowerASCII(left[i]) != lowerASCII(right[i]) {
			return false
		}
	}
	return true
}
