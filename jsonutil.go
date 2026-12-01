package desensitize

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

func decodeJSON(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, err
	}
	var extra any
	if err := dec.Decode(&extra); err == nil {
		return nil, fmt.Errorf("unexpected trailing JSON value")
	}
	return value, nil
}

func decodeInto(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return dec.Decode(dst)
}

func normalizeJSONValue(value any) (any, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return decodeJSON(data)
}

func cloneJSON(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, child := range v {
			out[key] = cloneJSON(child)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, child := range v {
			out[i] = cloneJSON(child)
		}
		return out
	default:
		return v
	}
}

func equalJSON(a, b any) bool {
	if aNumber, ok := numericLiteral(a); ok {
		bNumber, ok := numericLiteral(b)
		return ok && numericLiteralEqual(aNumber, bNumber)
	}
	switch av := a.(type) {
	case nil:
		return b == nil
	case string:
		bv, ok := b.(string)
		return ok && av == bv
	case bool:
		bv, ok := b.(bool)
		return ok && av == bv
	case map[string]any:
		bv, ok := b.(map[string]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for key, child := range av {
			other, ok := bv[key]
			if !ok || !equalJSON(child, other) {
				return false
			}
		}
		return true
	case []any:
		bv, ok := b.([]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for i := range av {
			if !equalJSON(av[i], bv[i]) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func numericLiteral(value any) (string, bool) {
	switch v := value.(type) {
	case json.Number:
		return v.String(), true
	case int:
		return strconv.FormatInt(int64(v), 10), true
	case int64:
		return strconv.FormatInt(v, 10), true
	case int32:
		return strconv.FormatInt(int64(v), 10), true
	case uint:
		return strconv.FormatUint(uint64(v), 10), true
	case uint64:
		return strconv.FormatUint(v, 10), true
	case uint32:
		return strconv.FormatUint(uint64(v), 10), true
	case float64:
		return strconv.FormatFloat(v, 'g', -1, 64), true
	case float32:
		return strconv.FormatFloat(float64(v), 'g', -1, 32), true
	default:
		return "", false
	}
}

func numericLiteralEqual(left, right string) bool {
	left = strings.TrimSpace(left)
	right = strings.TrimSpace(right)
	if isIntegerLiteral(left) && isIntegerLiteral(right) {
		return normalizeIntegerLiteral(left) == normalizeIntegerLiteral(right)
	}
	leftFloat, leftErr := strconv.ParseFloat(left, 64)
	rightFloat, rightErr := strconv.ParseFloat(right, 64)
	return leftErr == nil && rightErr == nil && leftFloat == rightFloat
}

func isIntegerLiteral(value string) bool {
	if value == "" {
		return false
	}
	for i, r := range value {
		if i == 0 && (r == '+' || r == '-') {
			continue
		}
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func normalizeIntegerLiteral(value string) string {
	sign := ""
	if strings.HasPrefix(value, "-") {
		sign = "-"
		value = value[1:]
	} else if strings.HasPrefix(value, "+") {
		value = value[1:]
	}
	value = strings.TrimLeft(value, "0")
	if value == "" {
		return "0"
	}
	return sign + value
}

func numberValue(value any) (float64, bool) {
	switch v := value.(type) {
	case json.Number:
		f, err := v.Float64()
		return f, err == nil
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case int32:
		return float64(v), true
	case uint:
		return float64(v), true
	case uint64:
		return float64(v), true
	default:
		return 0, false
	}
}

func stringValue(value any) (string, bool) {
	switch v := value.(type) {
	case string:
		return v, true
	case json.Number:
		return v.String(), true
	case bool:
		return strconv.FormatBool(v), true
	default:
		return "", false
	}
}

func lengthValue(value any) (int, bool) {
	switch v := value.(type) {
	case string:
		return len([]rune(v)), true
	case []any:
		return len(v), true
	case map[string]any:
		return len(v), true
	default:
		return 0, false
	}
}

func jsonPathEscapeKey(key string) string {
	if key == "" {
		return `[""]`
	}
	if strings.ContainsAny(key, ".[]\"\\") {
		replacer := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
		return `["` + replacer.Replace(key) + `"]`
	}
	return "." + key
}

func appendJSONPath(base, key string) string {
	return base + jsonPathEscapeKey(key)
}

func appendJSONIndex(base string, index int) string {
	return base + "[" + strconv.Itoa(index) + "]"
}

func isWithinPath(path, base string) bool {
	return path == base ||
		strings.HasPrefix(path, base+".") ||
		strings.HasPrefix(path, base+"[")
}
