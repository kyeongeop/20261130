package logmask

import "encoding/json"

// MaskedReplacement replaces sensitive values and text patterns.
const MaskedReplacement = "******"

// ReasonLineTooLong marks a line skipped because it exceeded MaxLineBytes.
const ReasonLineTooLong = "line_too_long"

// ReasonThroughput marks unread remainder skipped because MaxTotalBytes was hit.
const ReasonThroughput = "total_throughput_exceeded"

// defaultSensitiveKeys are JSON object keys whose values must be masked.
// Matching is case-insensitive and ignores '_' and '-' in the key.
var defaultSensitiveKeys = map[string]struct{}{
	"password":      {},
	"passwd":        {},
	"pwd":           {},
	"secret":        {},
	"token":         {},
	"apikey":        {},
	"authorization": {},
	"auth":          {},
	"mobile":        {},
	"phone":         {},
	"telephone":     {},
	"email":         {},
	"mail":          {},
	"idcard":        {},
	"ssn":           {},
	"bankcard":      {},
	"cardno":        {},
}

// Masker desensitizes log lines. It holds no large buffers and is safe to
// reuse for every line of a multi-GB stream.
type Masker struct {
	sensitive map[string]struct{}
	jsonOn    bool
	textOn    bool
}

// NewMasker builds a Masker with the built-in sensitive key set.
func NewMasker(maskJSON, maskText bool) *Masker {
	return &Masker{sensitive: defaultSensitiveKeys, jsonOn: maskJSON, textOn: maskText}
}

// NewMaskerWithKeys builds a Masker with caller-supplied sensitive keys.
func NewMaskerWithKeys(keys []string, maskJSON, maskText bool) *Masker {
	set := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		set[normalizeKey(key)] = struct{}{}
	}
	return &Masker{sensitive: set, jsonOn: maskJSON, textOn: maskText}
}

func normalizeKey(key string) string {
	out := make([]byte, 0, len(key))
	for i := 0; i < len(key); i++ {
		ch := key[i]
		if ch == '_' || ch == '-' {
			continue
		}
		if ch >= 'A' && ch <= 'Z' {
			ch += 'a' - 'A'
		}
		out = append(out, ch)
	}
	return string(out)
}

func (m *Masker) isSensitiveKey(key string) bool {
	normalized := normalizeKey(key)
	if _, ok := m.sensitive[normalized]; ok {
		return true
	}
	for _, prefix := range []string{"auth", "api"} {
		if len(normalized) > len(prefix) && normalized[:len(prefix)] == prefix {
			rest := normalized[len(prefix):]
			if _, ok := m.sensitive[rest]; ok {
				return true
			}
		}
	}
	return false
}

// byteBuilder is a minimal io.Writer over a byte slice so json.Encoder can be
// used without importing io.
type byteBuilder struct {
	b []byte
}

func (x *byteBuilder) Write(p []byte) (int, error) {
	x.b = append(x.b, p...)
	return len(p), nil
}

// Mask desensitizes one log line and returns a newly allocated result.
func (m *Masker) Mask(line []byte) []byte {
	if m.jsonOn && looksLikeJSON(line) {
		if masked, ok := m.maskJSON(line); ok {
			return masked
		}
	}
	if m.textOn {
		return maskTextPatterns(line)
	}
	out := make([]byte, len(line))
	copy(out, line)
	return out
}

func looksLikeJSON(line []byte) bool {
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case ' ', '\t', '\r':
			continue
		case '{', '[':
			return true
		default:
			return false
		}
	}
	return false
}

func (m *Masker) maskJSON(line []byte) ([]byte, bool) {
	var decoded interface{}
	if json.Unmarshal(line, &decoded) != nil {
		return nil, false
	}
	m.redactValue(decoded)
	builder := &byteBuilder{b: make([]byte, 0, len(line)+16)}
	enc := json.NewEncoder(builder)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(decoded); err != nil {
		return nil, false
	}
	out := builder.b
	// Encoder.Encode always appends one trailing newline.
	if len(out) > 0 && out[len(out)-1] == '\n' {
		out = out[:len(out)-1]
	}
	return out, true
}

func (m *Masker) redactValue(value interface{}) {
	switch typed := value.(type) {
	case map[string]interface{}:
		for key, child := range typed {
			if m.isSensitiveKey(key) {
				typed[key] = MaskedReplacement
				continue
			}
			m.redactValue(child)
		}
	case []interface{}:
		for _, child := range typed {
			m.redactValue(child)
		}
	}
}
