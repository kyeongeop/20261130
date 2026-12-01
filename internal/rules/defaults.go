package rules

// defaultRules ships with the service so a fresh deployment can mask data
// immediately; every rule is editable afterwards via the visual UI.
func defaultRules() []Rule {
	return []Rule{
		{
			ID: "r-phone", Name: "手机号脱敏", FieldPath: "user.phone",
			ValueType: TypeString, Action: ActionMask,
			Params:   ActionParams{MaskChar: "*", KeepPrefix: 3, KeepSuffix: 2},
			Priority: 10, Enabled: true,
			Exceptions: []Exception{{ContextPath: "env", Values: []string{"dev", "test"}}},
		},
		{
			ID: "r-idcard", Name: "身份证号脱敏", FieldPath: "user.idCard",
			ValueType: TypeString, Action: ActionMask,
			Params:   ActionParams{MaskChar: "*", KeepPrefix: 1, KeepSuffix: 1},
			Priority: 20, Enabled: true,
		},
		{
			ID: "r-password", Name: "密码移除", FieldPath: "*.password",
			ValueType: TypeAny, Action: ActionRemove,
			Priority: 30, Enabled: true,
		},
		{
			ID: "r-token", Name: "令牌哈希", FieldPath: "headers.authorization",
			ValueType: TypeString, Action: ActionHash,
			Priority: 40, Enabled: true,
		},
	}
}
