package mask

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Processor 在规则与例外之上执行逐行脱敏。
type Processor struct {
	rules *CompiledRuleSet
	store *ExceptionStore
	stats Stats
}

func NewProcessor(rules *CompiledRuleSet, store *ExceptionStore) *Processor {
	return &Processor{rules: rules, store: store}
}

func (p *Processor) Stats() Stats { return p.stats }

// ProcessLine 自动识别 JSON 对象行与纯文本行并脱敏。
func (p *Processor) ProcessLine(line string) (string, error) {
	p.stats.Lines++
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "{") {
		var obj map[string]any
		if err := json.Unmarshal([]byte(trimmed), &obj); err == nil {
			out := p.walkObject(obj, nil, line)
			data, err := json.Marshal(out)
			if err != nil {
				return "", err
			}
			return string(data), nil
		}
	}
	return p.maskText("", line, nil), nil
}

func (p *Processor) walkObject(obj map[string]any, chain []map[string]string, line string) map[string]any {
	level := siblingContext(obj)
	nextChain := append(append([]map[string]string{}, chain...), level)

	out := make(map[string]any, len(obj))
	// 稳定输出顺序，便于排障与测试。
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, k := range keys {
		out[k] = p.walkValue(k, obj[k], nextChain, line)
	}
	return out
}

func (p *Processor) walkValue(field string, v any, chain []map[string]string, line string) any {
	switch t := v.(type) {
	case map[string]any:
		return p.walkObject(t, chain, line)
	case []any:
		arr := make([]any, len(t))
		for i, item := range t {
			arr[i] = p.walkValue(field, item, chain, line)
		}
		return arr
	case string:
		return p.maskString(field, t, chain, line)
	default:
		return v
	}
}

// siblingContext 收集同一对象内的标量字段，作为“周围上下文”。
func siblingContext(obj map[string]any) map[string]string {
	ctx := map[string]string{}
	for k, v := range obj {
		switch t := v.(type) {
		case string:
			ctx[k] = t
		case bool:
			ctx[k] = fmt.Sprint(t)
		case float64:
			ctx[k] = fmt.Sprint(t)
		case nil:
			ctx[k] = ""
		}
	}
	return ctx
}

func (p *Processor) maskString(field, value string, chain []map[string]string, line string) string {
	spans := p.rules.MatchValue(value)
	if fr, ok := p.rules.MatchField(field); ok {
		spans = append(spans, Span{
			Start:       0,
			End:         len(value),
			Category:    fr.Category,
			Overridable: fr.Overridable,
			Source:      "field:" + fr.Pattern,
		})
		spans = mergeSpans(spans)
	}
	if len(spans) == 0 {
		return value
	}
	return p.applySpans(field, value, spans, chain, line)
}

func (p *Processor) maskText(field, text string, chain []map[string]string) string {
	spans := p.rules.MatchValue(text)
	if len(spans) == 0 {
		return text
	}
	return p.applySpans(field, text, spans, chain, text)
}

func (p *Processor) applySpans(field, value string, spans []Span, chain []map[string]string, line string) string {
	replaced := false
	// 从右往左替换，偏移量不会失效。
	for i := len(spans) - 1; i >= 0; i-- {
		sp := spans[i]
		hit := value[sp.Start:sp.End]
		exc, matched := p.store.Match(field, hit, chain, line)
		if matched && sp.Overridable {
			p.stats.KeptByException++
			continue
		}
		if matched {
			// 有例外但命中明确的密钥/真实令牌：例外被硬性拦截。
			p.stats.BlockedHard++
			_ = exc
		}
		value = value[:sp.Start] + "[REDACTED:" + sp.Category + "]" + value[sp.End:]
		replaced = true
	}
	if replaced {
		p.stats.Masked++
	}
	return value
}
