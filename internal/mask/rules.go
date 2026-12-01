package mask

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

// CompiledRuleSet 是加载并编译后的规则集合。
type CompiledRuleSet struct {
	RuleSet
	compiledValues []*compiledValue
}

type compiledValue struct {
	rule ValueRule
	re   *regexp.Regexp
}

// LoadRules 从仓库内的 JSON 文件加载规则，并记录字节哈希。
func LoadRules(path string) (*CompiledRuleSet, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取规则文件失败: %w", err)
	}
	var rs RuleSet
	if err := json.Unmarshal(raw, &rs); err != nil {
		return nil, fmt.Errorf("解析规则文件失败: %w", err)
	}
	sum := sha256.Sum256(raw)
	rs.hash = hex.EncodeToString(sum[:])
	rs.loadedAt = time.Now().UTC()

	cs := &CompiledRuleSet{RuleSet: rs}
	for _, vr := range rs.ValueRules {
		re, err := regexp.Compile(vr.Regex)
		if err != nil {
			return nil, fmt.Errorf("值规则 %q 正则无效: %w", vr.Name, err)
		}
		cs.compiledValues = append(cs.compiledValues, &compiledValue{rule: vr, re: re})
	}
	return cs, nil
}

// MatchField 返回小写子串命中的字段规则；多条命中时优先不可覆盖的规则。
func (cs *CompiledRuleSet) MatchField(field string) (FieldRule, bool) {
	needle := strings.ToLower(field)
	var found FieldRule
	hit := false
	for _, fr := range cs.FieldRules {
		if strings.Contains(needle, fr.Pattern) {
			if !hit || (!fr.Overridable && found.Overridable) {
				found = fr
				hit = true
			}
		}
	}
	return found, hit
}

// MatchValue 在文本上运行所有值规则，返回命中区间。
func (cs *CompiledRuleSet) MatchValue(text string) []Span {
	var spans []Span
	for _, cv := range cs.compiledValues {
		for _, loc := range cv.re.FindAllStringIndex(text, -1) {
			spans = append(spans, Span{
				Start:       loc[0],
				End:         loc[1],
				Category:    cv.rule.Category,
				Overridable: cv.rule.Overridable,
				Source:      "value:" + cv.rule.Name,
			})
		}
	}
	if cs.GenericToken.Enabled {
		spans = append(spans, cs.detectGenericTokens(text)...)
	}
	return mergeSpans(spans)
}

// mergeSpans 合并重叠区间：
// 不可覆盖的命中优先；区间互相包含时保留更长的，避免邮箱被局部脱敏。
func mergeSpans(in []Span) []Span {
	keep := make([]Span, 0, len(in))
	for _, s := range in {
		taken := false
		for i, existing := range keep {
			if s.Start >= existing.End || existing.Start >= s.End {
				continue // 不重叠
			}
			taken = true
			// 不可覆盖的命中永远胜出。
			if existing.Overridable && !s.Overridable {
				keep[i] = s
				continue
			}
			if !existing.Overridable && s.Overridable {
				continue
			}
			// 同级时保留更长的区间（如整段邮箱覆盖内部子串）。
			if spanLen(s) > spanLen(existing) {
				keep[i] = s
			}
		}
		if !taken {
			keep = append(keep, s)
		}
	}
	return keep
}

func spanLen(s Span) int { return s.End - s.Start }
