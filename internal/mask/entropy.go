package mask

import (
	"math"
	"regexp"
)

var tokenRunRe = regexp.MustCompile(`[A-Za-z0-9._~+/=-]{8,}`)

var placeholderRe = regexp.MustCompile(`(?i)(example|sample|dummy|test|fake|mock|placeholder|changeme|your[_-]?token|your[_-]?key|redacted|xxxx+)`)

// detectGenericTokens 识别没有专用正则、但结构上像真实令牌的高熵串。
// 占位符 / 示例值不会被识别为真实令牌，因此它们仍可被例外覆盖。
func (cs *CompiledRuleSet) detectGenericTokens(text string) []Span {
	cfg := cs.GenericToken
	var spans []Span
	for _, loc := range tokenRunRe.FindAllStringIndex(text, -1) {
		token := text[loc[0]:loc[1]]
		if len(token) < cfg.MinLength {
			continue
		}
		if isPlaceholder(token) {
			continue
		}
		if charClassCount(token) < cfg.MinCharClass {
			continue
		}
		if shannonEntropy(token) < cfg.MinEntropy {
			continue
		}
		spans = append(spans, Span{
			Start:       loc[0],
			End:         loc[1],
			Category:    cfg.Category,
			Overridable: false,
			Source:      "value:generic_token",
		})
	}
	return spans
}

func isPlaceholder(token string) bool {
	return placeholderRe.MatchString(token)
}

// charClassCount 统计出现了几类字符（小写、大写、数字、符号）。
func charClassCount(s string) int {
	classes := 0
	hasLower, hasUpper, hasDigit, hasSymbol := false, false, false, false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z':
			hasLower = true
		case r >= 'A' && r <= 'Z':
			hasUpper = true
		case r >= '0' && r <= '9':
			hasDigit = true
		default:
			hasSymbol = true
		}
	}
	for _, b := range [4]bool{hasLower, hasUpper, hasDigit, hasSymbol} {
		if b {
			classes++
		}
	}
	return classes
}

// shannonEntropy 计算以 2 为底的香农熵。
func shannonEntropy(s string) float64 {
	if s == "" {
		return 0
	}
	counts := map[rune]int{}
	for _, r := range s {
		counts[r]++
	}
	entropy := 0.0
	n := float64(len([]rune(s)))
	for _, c := range counts {
		p := float64(c) / n
		entropy -= p * math.Log2(p)
	}
	return entropy
}
