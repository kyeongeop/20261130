package variables

import (
	"encoding/json"
	"regexp"
	"strings"
)

// ValueType describes the JSON representation accepted for a variable.
type ValueType string

const (
	TypeString ValueType = "string"
	TypeNumber ValueType = "number"
	TypeBool   ValueType = "bool"
	TypePath   ValueType = "path"
	TypeURL    ValueType = "url"
)

var urlPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://[^/\s]+`)

func (t ValueType) normalized() ValueType {
	switch strings.ToLower(strings.TrimSpace(string(t))) {
	case "string":
		return TypeString
	case "number", "float", "float64":
		return TypeNumber
	case "bool", "boolean":
		return TypeBool
	case "path", "filepath":
		return TypePath
	case "url", "uri":
		return TypeURL
	default:
		return ""
	}
}

func (t ValueType) valid() bool {
	return t.normalized() != ""
}

func (t ValueType) stringLike() bool {
	switch t.normalized() {
	case TypeString, TypePath, TypeURL:
		return true
	default:
		return false
	}
}

func isPresent(raw json.RawMessage) bool {
	trimmed := strings.TrimSpace(string(raw))
	return trimmed != "" && trimmed != "null"
}

func decodeValue(variable string, raw json.RawMessage, environment string, valueType ValueType, pattern *regexp.Regexp) (any, error) {
	if !isPresent(raw) {
		return nil, valueError(variable, environment, "value is empty")
	}

	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil, valueError(variable, environment, "value is not valid JSON")
	}

	var value any
	switch valueType.normalized() {
	case TypeString:
		text, ok := decoded.(string)
		if !ok {
			return nil, valueError(variable, environment, "expected string")
		}
		value = text
	case TypePath:
		text, ok := decoded.(string)
		if !ok {
			return nil, valueError(variable, environment, "expected path string")
		}
		if strings.TrimSpace(text) == "" {
			return nil, valueError(variable, environment, "path must not be empty")
		}
		value = text
	case TypeURL:
		text, ok := decoded.(string)
		if !ok {
			return nil, valueError(variable, environment, "expected URL string")
		}
		if !urlPattern.MatchString(text) {
			return nil, valueError(variable, environment, "URL must include a scheme and host")
		}
		value = text
	case TypeNumber:
		number, ok := decoded.(float64)
		if !ok {
			return nil, valueError(variable, environment, "expected number")
		}
		value = number
	case TypeBool:
		boolean, ok := decoded.(bool)
		if !ok {
			return nil, valueError(variable, environment, "expected boolean")
		}
		value = boolean
	default:
		return nil, profileError(variable, "unknown value type "+string(valueType))
	}

	if pattern != nil {
		text, ok := value.(string)
		if !ok {
			return nil, profileError(variable, "pattern requires a string-like type")
		}
		if !pattern.MatchString(text) {
			return nil, valueError(variable, environment, "value does not match pattern "+pattern.String())
		}
	}
	return value, nil
}
