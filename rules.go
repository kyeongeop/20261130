package desens

// MaskMode 描述单个字段的脱敏方式。
type MaskMode string

const (
	// ModeMask 整体替换为 ***。
	ModeMask MaskMode = "mask"
	// ModeKeepLast4 仅保留末 4 位，其余替换为 *。
	ModeKeepLast4 MaskMode = "keep_last4"
	// ModeDrop 删除该字段（误删诊断字段的事故即由该模式引起）。
	ModeDrop MaskMode = "drop"
)

// MaskRule 单条字段脱敏规则。
type MaskRule struct {
	Field string   `json:"field"`
	Mode  MaskMode `json:"mode"`
}

// RuleSet 一个版本的完整脱敏规则。
type RuleSet struct {
	Version string     `json:"version"`
	Rules   []MaskRule `json:"rules"`
}

// ruleFor 返回字段对应的脱敏模式，未命中时返回空。
func (rs RuleSet) ruleFor(field string) (MaskMode, bool) {
	for _, r := range rs.Rules {
		if r.Field == field {
			return r.Mode, true
		}
	}
	return "", false
}

// maskValue 按模式处理单个字符串值。
func maskValue(mode MaskMode, value string) string {
	switch mode {
	case ModeMask:
		return "***"
	case ModeKeepLast4:
		if len(value) <= 4 {
			return value
		}
		masked := make([]byte, len(value))
		for i := range masked {
			masked[i] = '*'
		}
		copy(masked[len(masked)-4:], value[len(value)-4:])
		return string(masked)
	default:
		return value
	}
}
