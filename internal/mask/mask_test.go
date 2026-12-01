package mask

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testRules = `{
  "version": 1,
  "field_rules": [
    {"pattern": "token", "category": "token", "overridable": false},
    {"pattern": "email", "category": "email", "overridable": true}
  ],
  "value_rules": [
    {"name": "email", "category": "email", "overridable": true,
     "regex": "[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\\.[A-Za-z]{2,}"},
    {"name": "jwt", "category": "jwt", "overridable": false,
     "regex": "eyJ[A-Za-z0-9_-]+\\.[A-Za-z0-9_-]+\\.[A-Za-z0-9_-]+"}
  ],
  "generic_token_detection": {
    "enabled": true, "category": "generic_token",
    "min_length": 24, "min_entropy": 3.8, "min_char_classes": 3
  }
}`

func loadTestRules(t *testing.T) *CompiledRuleSet {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "rules.json")
	if err := os.WriteFile(path, []byte(testRules), 0o644); err != nil {
		t.Fatal(err)
	}
	cs, err := LoadRules(path)
	if err != nil {
		t.Fatal(err)
	}
	return cs
}

func TestFieldAndValueMasking(t *testing.T) {
	cs := loadTestRules(t)
	store := &ExceptionStore{Exceptions: []Exception{}}
	p := NewProcessor(cs, store)

	line := `{"email":"fixture@example.com","token":"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c"}`
	out, err := p.ProcessLine(line)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "fixture@example.com") {
		t.Fatalf("邮箱应被脱敏: %s", out)
	}
	if strings.Contains(out, "SflKxwRJSMe") {
		t.Fatalf("JWT 应被脱敏: %s", out)
	}
	if !strings.Contains(out, "[REDACTED:jwt]") {
		t.Fatalf("缺少 JWT 脱敏标记: %s", out)
	}
}

func TestExceptionKeepsOverridableWithContext(t *testing.T) {
	cs := loadTestRules(t)
	store := &ExceptionStore{Exceptions: []Exception{}}
	exc, err := store.AddException(cs, Exception{
		Value:   "fixture@example.com",
		Field:   "email",
		Context: map[string]string{"env": "test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if exc.Status != StatusActive {
		t.Fatalf("新例外应为 active，实际 %s", exc.Status)
	}

	p := NewProcessor(cs, store)
	keep, _ := p.ProcessLine(`{"env":"test","email":"fixture@example.com"}`)
	if !strings.Contains(keep, "fixture@example.com") {
		t.Fatalf("满足上下文的例外应保留原值: %s", keep)
	}

	maskOut, _ := p.ProcessLine(`{"env":"production","email":"fixture@example.com"}`)
	if strings.Contains(maskOut, "fixture@example.com") {
		t.Fatalf("不满足上下文时应脱敏: %s", maskOut)
	}
}

func TestExceptionCannotOverrideHardSecret(t *testing.T) {
	cs := loadTestRules(t)
	store := &ExceptionStore{Exceptions: []Exception{}}
	jwt := "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c"

	if _, err := store.AddException(cs, Exception{Value: jwt}); err == nil {
		t.Fatal("为 JWT 添加例外必须被拒绝")
	}
	if _, err := store.AddException(cs, Exception{Field: "token", Value: "whatever"}); err == nil {
		t.Fatal("为硬密钥字段添加例外必须被拒绝")
	}
}

func TestHardSecretMaskedEvenWithMatchingException(t *testing.T) {
	cs := loadTestRules(t)
	jwt := "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c"
	// 绕过 AddException 的写入期拦截，直接构造一条非法例外，验证运行期硬拦截。
	store := &ExceptionStore{Exceptions: []Exception{{
		ID: "exc_forced", Value: jwt, Status: StatusActive,
	}}}
	p := NewProcessor(cs, store)
	out, err := p.ProcessLine(`{"message":"` + jwt + `"}`)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, jwt) {
		t.Fatalf("硬令牌即使存在匹配例外也必须脱敏: %s", out)
	}
	if p.Stats().BlockedHard != 1 {
		t.Fatalf("应记录一次硬拦截，实际 %+v", p.Stats())
	}
}

func TestReevaluateMarksInvalidAndUnverified(t *testing.T) {
	cs := loadTestRules(t)
	store := &ExceptionStore{Exceptions: []Exception{
		{ID: "a", Value: "fixture@example.com", Context: map[string]string{"env": "test"}, Status: StatusActive, RuleHash: "old"},
		{ID: "b", Value: "not-sensitive-anymore", Status: StatusActive, RuleHash: "old"},
	}, RuleHash: "old"}

	res, err := store.Reevaluate(cs, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.RuleChanged {
		t.Fatal("旧哈希与当前不同应判定规则已变化")
	}
	if len(res.Invalid) != 1 || res.Invalid[0].ID != "b" {
		t.Fatalf("值不再敏感的例外应标记失效: %+v", res.Invalid)
	}

	data := strings.NewReader(`{"env":"production","email":"fixture@example.com"}` + "\n")
	res2, err := store.Reevaluate(cs, data)
	if err != nil {
		t.Fatal(err)
	}
	if len(res2.Unverified) != 1 || res2.Unverified[0].ID != "a" {
		t.Fatalf("上下文缺失应标记未验证: %+v", res2.Unverified)
	}
}

func TestGenericTokenDetectorSkipsPlaceholders(t *testing.T) {
	cs := loadTestRules(t)
	realToken := "sk-live-9f8e7d6c5b4a39281706f5e4d3c2b1a0"
	placeholder := "ghp_testtoken1234567890abcdefghijklmnop"

	realSpans := cs.MatchValue(realToken)
	if len(realSpans) == 0 || realSpans[0].Overridable {
		t.Fatalf("高熵真实令牌应识别为不可覆盖: %+v", realSpans)
	}
	for _, sp := range cs.MatchValue(placeholder) {
		if sp.Category == "generic_token" {
			t.Fatalf("占位符不应被识别为真实令牌: %+v", sp)
		}
	}
}
