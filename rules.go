// Package logmask applies one immutable set of redaction rules to
// newline-delimited JSON logs. ProcessStream is intended for live, long-lived
// input, while ProcessBatch imports files and retains rejected records with
// their original line numbers.
package logmask

import (
	"fmt"
	"regexp"
	"strings"
)

// Sensitive data categories. They are also used in the default placeholders.
const (
	CategoryEmail    = "EMAIL"
	CategoryPhone    = "PHONE"
	CategoryIDCard   = "ID_CARD"
	CategoryBankCard = "BANK_CARD"
	CategoryToken    = "TOKEN"
	CategorySecret   = "SECRET"
)

// FieldRule masks the complete value when a JSON object key matches Name.
// Matching is case-insensitive and ignores separators such as "_" and "-".
type FieldRule struct {
	Name     string
	Category string
}

// ValueRule replaces matching substrings inside JSON string values.
type ValueRule struct {
	Pattern  string
	Category string
}

// RuleSet is the rule configuration shared by streaming and batch processing.
// NewMasker compiles and copies it, so callers may reuse or mutate their copy
// after construction.
type RuleSet struct {
	Fields []FieldRule
	Values []ValueRule
}

// DefaultRuleSet returns the built-in rules used by NewDefaultMasker.
func DefaultRuleSet() RuleSet {
	return RuleSet{
		Fields: []FieldRule{
			{Name: "email", Category: CategoryEmail},
			{Name: "emailaddr", Category: CategoryEmail},
			{Name: "emailaddress", Category: CategoryEmail},
			{Name: "mail", Category: CategoryEmail},
			{Name: "phone", Category: CategoryPhone},
			{Name: "phoneno", Category: CategoryPhone},
			{Name: "phonenumber", Category: CategoryPhone},
			{Name: "mobile", Category: CategoryPhone},
			{Name: "mobileno", Category: CategoryPhone},
			{Name: "mobilenumber", Category: CategoryPhone},
			{Name: "mobilephone", Category: CategoryPhone},
			{Name: "tel", Category: CategoryPhone},
			{Name: "telephone", Category: CategoryPhone},
			{Name: "idcard", Category: CategoryIDCard},
			{Name: "idcardnumber", Category: CategoryIDCard},
			{Name: "idno", Category: CategoryIDCard},
			{Name: "idnumber", Category: CategoryIDCard},
			{Name: "identitycard", Category: CategoryIDCard},
			{Name: "identitycardnumber", Category: CategoryIDCard},
			{Name: "identitynumber", Category: CategoryIDCard},
			{Name: "nationalid", Category: CategoryIDCard},
			{Name: "ssn", Category: CategoryIDCard},
			{Name: "bankcard", Category: CategoryBankCard},
			{Name: "cardno", Category: CategoryBankCard},
			{Name: "cardnumber", Category: CategoryBankCard},
			{Name: "creditcard", Category: CategoryBankCard},
			{Name: "debitcard", Category: CategoryBankCard},
			{Name: "password", Category: CategorySecret},
			{Name: "passwordconfirmation", Category: CategorySecret},
			{Name: "passwordhash", Category: CategorySecret},
			{Name: "passwd", Category: CategorySecret},
			{Name: "passwdhash", Category: CategorySecret},
			{Name: "pwd", Category: CategorySecret},
			{Name: "pwdhash", Category: CategorySecret},
			{Name: "secret", Category: CategorySecret},
			{Name: "secretkey", Category: CategorySecret},
			{Name: "clientsecret", Category: CategorySecret},
			{Name: "privatekey", Category: CategorySecret},
			{Name: "credential", Category: CategorySecret},
			{Name: "credentials", Category: CategorySecret},
			{Name: "cookie", Category: CategorySecret},
			{Name: "token", Category: CategoryToken},
			{Name: "accesstoken", Category: CategoryToken},
			{Name: "refreshtoken", Category: CategoryToken},
			{Name: "idtoken", Category: CategoryToken},
			{Name: "apikey", Category: CategoryToken},
			{Name: "authorization", Category: CategoryToken},
			{Name: "auth", Category: CategoryToken},
			{Name: "sessionid", Category: CategoryToken},
			{Name: "jwt", Category: CategoryToken},
		},
		Values: []ValueRule{
			{Pattern: `[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`, Category: CategoryEmail},
			{Pattern: `(?i)\bBearer[ \t]+[A-Za-z0-9._~+/=-]{8,}`, Category: CategoryToken},
			{Pattern: `\beyJ[A-Za-z0-9_-]*\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\b`, Category: CategoryToken},
			{Pattern: `\b(?:sk|rk)-[A-Za-z0-9_-]{16,}\b`, Category: CategoryToken},
			{Pattern: `\bgh[pousr]_[A-Za-z0-9]{20,}\b`, Category: CategoryToken},
			{Pattern: `\bxox[baprs]-[A-Za-z0-9-]{10,}\b`, Category: CategoryToken},
			{Pattern: `\b1[3-9][0-9]{9}\b`, Category: CategoryPhone},
			{Pattern: `\b[1-9][0-9]{5}(?:18|19|20)[0-9]{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12][0-9]|3[01])[0-9]{3}[0-9Xx]\b`, Category: CategoryIDCard},
			{Pattern: `\b(?:[0-9]{4}[ -]?){3,4}[0-9]{1,4}\b`, Category: CategoryBankCard},
		},
	}
}

type compiledValueRule struct {
	category string
	pattern  *regexp.Regexp
}

// Masker applies a compiled, immutable set of redaction rules. It is safe for
// concurrent use.
type Masker struct {
	fields      []FieldRule
	values      []compiledValueRule
	placeholder func(string) string
}

// NewMasker validates and compiles rules.
func NewMasker(rules RuleSet) (*Masker, error) {
	masker := &Masker{
		fields: append([]FieldRule(nil), rules.Fields...),
		placeholder: func(category string) string {
			return "[REDACTED_" + category + "]"
		},
	}
	for _, rule := range rules.Fields {
		if strings.TrimSpace(rule.Name) == "" || strings.TrimSpace(rule.Category) == "" {
			return nil, fmt.Errorf("logmask: field rule name and category are required")
		}
	}
	for _, rule := range rules.Values {
		if strings.TrimSpace(rule.Pattern) == "" || strings.TrimSpace(rule.Category) == "" {
			return nil, fmt.Errorf("logmask: value rule pattern and category are required")
		}
		pattern, err := regexp.Compile(rule.Pattern)
		if err != nil {
			return nil, fmt.Errorf("logmask: compile value rule %q: %w", rule.Pattern, err)
		}
		masker.values = append(masker.values, compiledValueRule{
			category: rule.Category,
			pattern:  pattern,
		})
	}
	return masker, nil
}

var defaultMasker = func() *Masker {
	masker, err := NewMasker(DefaultRuleSet())
	if err != nil {
		panic(err)
	}
	return masker
}()

// NewDefaultMasker returns the immutable masker configured with
// DefaultRuleSet.
func NewDefaultMasker() *Masker {
	return defaultMasker
}

func normalizeField(name string) string {
	var normalized strings.Builder
	normalized.Grow(len(name))
	for index := 0; index < len(name); index++ {
		char := name[index]
		switch {
		case char >= 'A' && char <= 'Z':
			normalized.WriteByte(char + ('a' - 'A'))
		case (char >= 'a' && char <= 'z') || (char >= '0' && char <= '9'):
			normalized.WriteByte(char)
		}
	}
	return normalized.String()
}

func (masker *Masker) classifyField(path []string) string {
	for pathIndex := len(path) - 1; pathIndex >= 0; pathIndex-- {
		name := normalizeField(path[pathIndex])
		for _, rule := range masker.fields {
			candidate := normalizeField(rule.Name)
			if name == candidate || (len(candidate) >= 5 && strings.HasSuffix(name, candidate)) {
				return rule.Category
			}
		}
	}
	return ""
}

func (masker *Masker) maskString(value, category string) string {
	if category != "" {
		return masker.placeholder(category)
	}
	for _, rule := range masker.values {
		replacement := masker.placeholder(rule.category)
		value = rule.pattern.ReplaceAllStringFunc(value, func(string) string {
			return replacement
		})
	}
	return value
}
