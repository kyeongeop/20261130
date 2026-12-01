package mask

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// LoadExceptions 读取例外清单；文件不存在时返回空清单。
func LoadExceptions(path string) (*ExceptionStore, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &ExceptionStore{Exceptions: []Exception{}}, nil
		}
		return nil, fmt.Errorf("读取例外文件失败: %w", err)
	}
	var store ExceptionStore
	if err := json.Unmarshal(raw, &store); err != nil {
		return nil, fmt.Errorf("解析例外文件失败: %w", err)
	}
	if store.Exceptions == nil {
		store.Exceptions = []Exception{}
	}
	return &store, nil
}

// Save 以缩进 JSON 原子写回例外清单（先写临时文件再重命名）。
func (s *ExceptionStore) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	s.UpdatedAt = time.Now().UTC()
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// NewID 基于字段+值+上下文生成稳定 ID。
func NewID(field, value string, context map[string]string, contextText string) string {
	h := sha256.New()
	h.Write([]byte(strings.ToLower(strings.TrimSpace(field))))
	h.Write([]byte{0})
	h.Write([]byte(value))
	h.Write([]byte{0})
	for _, k := range sortedKeys(context) {
		h.Write([]byte(k))
		h.Write([]byte("="))
		h.Write([]byte(context[k]))
		h.Write([]byte{0})
	}
	h.Write([]byte(contextText))
	return "exc_" + hex.EncodeToString(h.Sum(nil))[:12]
}

// AddException 静态校验后加入例外。命中不可覆盖规则的请求直接拒绝。
func (s *ExceptionStore) AddException(cs *CompiledRuleSet, e Exception) (Exception, error) {
	if strings.TrimSpace(e.Value) == "" {
		return Exception{}, fmt.Errorf("例外必须提供 --value")
	}
	e.ID = NewID(e.Field, e.Value, e.Context, e.ContextText)
	for _, existing := range s.Exceptions {
		if existing.ID == e.ID {
			return Exception{}, fmt.Errorf("重复例外: %s", e.ID)
		}
	}

	if reason, hard := cs.StaticEvaluate(e); hard {
		return Exception{}, fmt.Errorf("拒绝例外：%s 命中不可覆盖的密钥/令牌规则（%s）", e.Value, reason)
	}

	e.CreatedAt = time.Now().UTC()
	e.RuleVersion, e.RuleHash = cs.Version, cs.Hash()
	e.Status = StatusActive
	e.InvalidReason = ""
	s.Exceptions = append(s.Exceptions, e)
	return e, nil
}

// StaticEvaluate 仅依据规则和值本身重新评估例外，不依赖具体日志数据。
// 返回失效原因；hard=true 表示撞到不可覆盖的密钥/令牌规则。
func (cs *CompiledRuleSet) StaticEvaluate(e Exception) (reason string, hard bool) {
	matchedAny := false
	for _, sp := range cs.MatchValue(e.Value) {
		matchedAny = true
		if !sp.Overridable {
			return sp.Category + " (" + sp.Source + ")", true
		}
	}
	if e.Field != "" {
		if fr, ok := cs.MatchField(e.Field); ok {
			matchedAny = true
			if !fr.Overridable {
				return fr.Category + " (field:" + fr.Pattern + ")", true
			}
		}
	}
	if !matchedAny {
		return ReasonValueNotDetected, false
	}
	return "", false
}

// Match 在一次具体命中上寻找生效的例外。
// field 为当前 JSON 字段名（纯文本行传空串），value 为命中的原文，
// contextChain 为从内到外的各层同级字段，line 为整行文本。
func (s *ExceptionStore) Match(field, value string, contextChain []map[string]string, line string) (Exception, bool) {
	for _, e := range s.Exceptions {
		if e.Status == StatusInvalid {
			continue
		}
		if e.Value != value {
			continue
		}
		if e.Field != "" && !strings.EqualFold(e.Field, field) {
			continue
		}
		if !contextSatisfied(e, contextChain, line) {
			continue
		}
		return e, true
	}
	return Exception{}, false
}

func contextSatisfied(e Exception, chain []map[string]string, line string) bool {
	if len(e.Context) == 0 && strings.TrimSpace(e.ContextText) == "" {
		return true
	}
	for k, v := range e.Context {
		if !contextChainHas(chain, k, v) {
			return false
		}
	}
	if e.ContextText != "" && !strings.Contains(line, e.ContextText) {
		return false
	}
	return true
}

func contextChainHas(chain []map[string]string, key, want string) bool {
	for _, level := range chain {
		if got, ok := level[key]; ok && got == want {
			return true
		}
	}
	return false
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	return keys
}
