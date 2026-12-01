package mask

import (
	"bufio"
	"encoding/json"
	"io"
	"strings"
	"time"
)

// AuditResult 汇总一次重新评估的结果。
type AuditResult struct {
	RuleChanged bool
	Baseline    bool
	Active      []Exception
	Invalid     []Exception
	Unverified  []Exception
}

// Reevaluate 基于当前规则重新评估全部旧例外，并回写新的规则版本/哈希。
// data 非 nil 时用它做数据驱动的上下文复核；为 nil 时只做静态评估。
func (s *ExceptionStore) Reevaluate(cs *CompiledRuleSet, data io.Reader) (*AuditResult, error) {
	res := &AuditResult{
		RuleChanged: s.RuleHash != "" && s.RuleHash != cs.Hash(),
		Baseline:    s.RuleHash == "",
	}

	observed := map[string]bool{}
	if data != nil {
		if err := collectObserved(cs, s, data, observed); err != nil {
			return nil, err
		}
	}

	now := time.Now().UTC()
	for i := range s.Exceptions {
		e := &s.Exceptions[i]
		e.RuleVersion = cs.Version
		e.RuleHash = cs.Hash()
		e.EvaluatedAt = now

		reason, hard := cs.StaticEvaluate(*e)
		switch {
		case hard:
			e.Status = StatusInvalid
			e.InvalidReason = ReasonHardSecret + ":" + reason
		case reason == ReasonValueNotDetected:
			e.Status = StatusInvalid
			e.InvalidReason = reason
		case data != nil && !observed[e.ID]:
			// 规则仍然覆盖该值，但提供的数据里没有再出现匹配的上下文。
			e.Status = StatusUnverified
			e.InvalidReason = ReasonContextMismatch
		default:
			e.Status = StatusActive
			e.InvalidReason = ""
		}

		switch e.Status {
		case StatusInvalid:
			res.Invalid = append(res.Invalid, *e)
		case StatusUnverified:
			res.Unverified = append(res.Unverified, *e)
		default:
			res.Active = append(res.Active, *e)
		}
	}
	s.RuleVersion = cs.Version
	s.RuleHash = cs.Hash()
	s.UpdatedAt = now
	return res, nil
}

// collectObserved 扫描数据，标记哪些例外在当前数据中仍能完整命中
// （字段、值、上下文三者同时满足）。
func collectObserved(cs *CompiledRuleSet, store *ExceptionStore, data io.Reader, observed map[string]bool) error {
	scanner := bufio.NewScanner(data)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "{") {
			var obj map[string]any
			if err := json.Unmarshal([]byte(trimmed), &obj); err == nil {
				scanObject(cs, store, obj, nil, line, observed)
				continue
			}
		}
		scanText(cs, store, line, observed)
	}
	return scanner.Err()
}

func scanObject(cs *CompiledRuleSet, store *ExceptionStore, obj map[string]any, chain []map[string]string, line string, observed map[string]bool) {
	level := siblingContext(obj)
	nextChain := append(append([]map[string]string{}, chain...), level)
	for k, v := range obj {
		switch t := v.(type) {
		case map[string]any:
			scanObject(cs, store, t, nextChain, line, observed)
		case []any:
			for _, item := range t {
				if child, ok := item.(map[string]any); ok {
					scanObject(cs, store, child, nextChain, line, observed)
				} else if str, ok := item.(string); ok {
					checkString(cs, store, k, str, nextChain, line, observed)
				}
			}
		case string:
			checkString(cs, store, k, t, nextChain, line, observed)
		}
	}
}

func checkString(cs *CompiledRuleSet, store *ExceptionStore, field, value string, chain []map[string]string, line string, observed map[string]bool) {
	spans := cs.MatchValue(value)
	if fr, ok := cs.MatchField(field); ok {
		spans = append(spans, Span{Start: 0, End: len(value), Category: fr.Category, Overridable: fr.Overridable, Source: "field:" + fr.Pattern})
		spans = mergeSpans(spans)
	}
	for _, sp := range spans {
		if exc, ok := store.Match(field, value[sp.Start:sp.End], chain, line); ok {
			observed[exc.ID] = true
		}
	}
}

func scanText(cs *CompiledRuleSet, store *ExceptionStore, line string, observed map[string]bool) {
	for _, sp := range cs.MatchValue(line) {
		if exc, ok := store.Match("", line[sp.Start:sp.End], nil, line); ok {
			observed[exc.ID] = true
		}
	}
}
