package desens

import (
	"bufio"
	"encoding/json"
	"os"
)

// AuditAction 审计动作类型。
type AuditAction string

const (
	ActionActivate AuditAction = "activate"
	ActionRollback AuditAction = "rollback"
)

// AuditEntry 记录一次规则版本生效事件：时间、操作人、动作与版本。
type AuditEntry struct {
	Time         string      `json:"time"`
	Operator     string      `json:"operator"`
	Action       AuditAction `json:"action"`
	Version      string      `json:"version"`
	PrevVersion  string      `json:"prev_version,omitempty"`
	InFlightNote string      `json:"in_flight_note,omitempty"`
}

// Store 负责规则版本与审计日志的磁盘持久化。
// 目录布局：<dir>/rules/<version>.json 与 <dir>/audit.log（JSON Lines）。
type Store struct {
	dir string
}

func NewStore(dir string) *Store {
	return &Store{dir: dir}
}

func (s *Store) rulesDir() string {
	return s.dir + "/rules"
}

func (s *Store) auditPath() string {
	return s.dir + "/audit.log"
}

// SaveRuleSet 将某个版本的规则写入磁盘。
func (s *Store) SaveRuleSet(rs RuleSet) error {
	if rs.Version == "" {
		return errString("ruleset version must not be empty")
	}
	if err := os.MkdirAll(s.rulesDir(), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(rs, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.rulesDir()+"/"+rs.Version+".json", data, 0o644)
}

// LoadRuleSet 按版本号读取规则。
func (s *Store) LoadRuleSet(version string) (RuleSet, error) {
	data, err := os.ReadFile(s.rulesDir() + "/" + version + ".json")
	if err != nil {
		return RuleSet{}, err
	}
	var rs RuleSet
	if err := json.Unmarshal(data, &rs); err != nil {
		return RuleSet{}, err
	}
	return rs, nil
}

// AppendAudit 追加一条审计记录（JSON Lines）。
func (s *Store) AppendAudit(e AuditEntry) error {
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(s.auditPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return err
	}
	if err := w.WriteByte('\n'); err != nil {
		return err
	}
	return w.Flush()
}

// ListAudit 按写入顺序读取全部审计记录。
func (s *Store) ListAudit() ([]AuditEntry, error) {
	f, err := os.Open(s.auditPath())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	var entries []AuditEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		var e AuditEntry
		if err := json.Unmarshal(line, &e); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, sc.Err()
}

type errString string

func (e errString) Error() string { return string(e) }
