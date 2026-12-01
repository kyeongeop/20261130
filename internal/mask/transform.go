package mask

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"

	"logmask/internal/rules"
)

// eligible reports whether node may be handled by the rule. keep/remove work
// on any JSON value; mask/hash only apply to scalar leaves whose value type
// matches the rule.
func eligible(node any, rule rules.Rule) bool {
	if rule.Action == rules.ActionKeep || rule.Action == rules.ActionRemove {
		return true
	}
	return isScalar(node) && typeMatches(node, rule.ValueType)
}

func isScalar(node any) bool {
	switch node.(type) {
	case string, float64, int, bool, nil:
		return true
	default:
		return false
	}
}

func typeMatches(node any, want rules.ValueType) bool {
	if want == rules.TypeAny {
		return true
	}
	switch node.(type) {
	case string:
		return want == rules.TypeString
	case float64, int:
		return want == rules.TypeNumber
	case bool:
		return want == rules.TypeBoolean
	default:
		return false
	}
}

// transform produces the replacement value for mask/hash actions. keep is a
// no-op (the first applicable rule wins, so later rules are blocked by
// visited); callers handle remove before reaching this function.
func transform(node any, rule rules.Rule) any {
	if rule.Action == rules.ActionKeep {
		return node
	}
	switch rule.Action {
	case rules.ActionHash:
		return hashValue(node)
	case rules.ActionMask:
		return maskValue(node, rule)
	default:
		return node
	}
}

func hashValue(node any) string {
	sum := sha256.Sum256([]byte(scalarText(node)))
	return "sha256:" + hex.EncodeToString(sum[:])[:16]
}

func maskValue(node any, rule rules.Rule) any {
	text, ok := node.(string)
	if !ok {
		return "***"
	}
	ch := rule.Params.MaskChar
	if ch == "" {
		ch = "*"
	}
	runes := []rune(text)
	prefix := rule.Params.KeepPrefix
	suffix := rule.Params.KeepSuffix
	if prefix < 0 {
		prefix = 0
	}
	if suffix < 0 {
		suffix = 0
	}
	if prefix+suffix >= len(runes) {
		return repeatRune(ch, len(runes))
	}
	masked := repeatRune(ch, len(runes)-prefix-suffix)
	return string(runes[:prefix]) + masked + string(runes[len(runes)-suffix:])
}

func repeatRune(ch string, count int) string {
	if count <= 0 {
		return ""
	}
	out := make([]rune, count)
	r := []rune(ch)[0]
	for i := range out {
		out[i] = r
	}
	return string(out)
}

func scalarText(node any) string {
	switch value := node.(type) {
	case string:
		return value
	case bool:
		return strconv.FormatBool(value)
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	case int:
		return strconv.Itoa(value)
	default:
		return ""
	}
}

// exceptionMatches skips a rule when any exception's context field equals one
// of its configured values.
func exceptionMatches(entry any, exceptions []rules.Exception) bool {
	for _, ex := range exceptions {
		segs, err := rules.ParsePath(ex.ContextPath)
		if err != nil {
			continue
		}
		value, found := lookup(entry, segs)
		if !found {
			continue
		}
		actual := scalarText(value)
		for _, allowed := range ex.Values {
			if actual == allowed {
				return true
			}
		}
	}
	return false
}

func lookup(node any, segs []rules.Segment) (any, bool) {
	current := node
	for _, seg := range segs {
		switch value := current.(type) {
		case map[string]any:
			if seg.Wildcard || seg.Name == "" {
				return nil, false
			}
			next, ok := value[seg.Name]
			if !ok {
				return nil, false
			}
			current = next
		case []any:
			if seg.Wildcard || seg.Index < 0 || seg.Index >= len(value) {
				return nil, false
			}
			current = value[seg.Index]
		default:
			return nil, false
		}
	}
	return current, true
}
