package desens

// InFlightPolicy 决定回滚/切换版本时正在处理中的任务使用哪版规则。
type InFlightPolicy string

const (
	// PolicyKeepOld 在途任务继续用启动时绑定的旧版规则跑完。
	PolicyKeepOld InFlightPolicy = "keep_old"
	// PolicySwitchNew 在途任务立即切换到新版（回滚后的）规则。
	PolicySwitchNew InFlightPolicy = "switch_new"
)

// JobStatus 描述一个任务当前实际使用的规则版本，
// 用于明确展示该文件用的是旧版还是已切到新版。
type JobStatus struct {
	JobID    string `json:"job_id"`
	Version  string `json:"version"`
	UsingOld bool   `json:"using_old"`
	Switched bool   `json:"switched"`
	Done     bool   `json:"done"`
}

type job struct {
	id        string
	inputPath string
	status    JobStatus
}

// Service 日志脱敏处理服务：管理规则版本、回滚与处理任务。
type Service struct {
	store  *Store
	now    func() string
	active string
	jobs   []*job
}

// NewService 创建服务。now 返回当前时间字符串（审计用），可为 nil。
func NewService(store *Store, now func() string) *Service {
	if now == nil {
		now = func() string { return "" }
	}
	return &Service{store: store, now: now}
}

// ActiveVersion 返回当前对新任务生效的规则版本。
func (s *Service) ActiveVersion() string {
	return s.active
}

// Activate 将指定版本设为生效版本，并记录生效时间与操作人。
func (s *Service) Activate(version, operator string) error {
	if _, err := s.store.LoadRuleSet(version); err != nil {
		return errString("cannot activate version " + version + ": " + err.Error())
	}
	prev := s.active
	s.active = version
	return s.store.AppendAudit(AuditEntry{
		Time:        s.now(),
		Operator:    operator,
		Action:      ActionActivate,
		Version:     version,
		PrevVersion: prev,
	})
}

// Rollback 回滚到上一次激活的版本。只影响之后启动的新任务；
// 在途任务按 policy 决定沿用旧版还是切到新版。
// 返回回滚后生效的版本号。
func (s *Service) Rollback(operator string, policy InFlightPolicy) (string, error) {
	entries, err := s.store.ListAudit()
	if err != nil {
		return "", err
	}
	target := ""
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Action == ActionActivate && entries[i].Version != s.active {
			target = entries[i].Version
			break
		}
	}
	if target == "" {
		return "", errString("no previous version to roll back to")
	}
	if _, err := s.store.LoadRuleSet(target); err != nil {
		return "", errString("rollback target " + target + " unavailable: " + err.Error())
	}
	prev := s.active
	s.active = target
	note := s.applyInFlightPolicy(target, policy)
	if err := s.store.AppendAudit(AuditEntry{
		Time:         s.now(),
		Operator:     operator,
		Action:       ActionRollback,
		Version:      target,
		PrevVersion:  prev,
		InFlightNote: note,
	}); err != nil {
		return "", err
	}
	return target, nil
}

// applyInFlightPolicy 按策略更新在途任务，返回写入审计的说明。
func (s *Service) applyInFlightPolicy(newActive string, policy InFlightPolicy) string {
	switched := 0
	kept := 0
	for _, j := range s.jobs {
		if j.status.Done {
			continue
		}
		if j.status.Version == newActive {
			continue
		}
		switch policy {
		case PolicySwitchNew:
			j.status.Version = newActive
			j.status.Switched = true
			j.status.UsingOld = false
			switched++
		default:
			j.status.UsingOld = true
			kept++
		}
	}
	if policy == PolicySwitchNew {
		return "in-flight: switched=" + itoa(switched)
	}
	return "in-flight: kept_old=" + itoa(kept)
}

// StartJob 以当前生效版本启动一个处理任务，版本随任务绑定。
func (s *Service) StartJob(id, inputPath string) JobStatus {
	st := JobStatus{JobID: id, Version: s.active}
	s.jobs = append(s.jobs, &job{id: id, inputPath: inputPath, status: st})
	return st
}

// JobStatuses 返回所有任务状态，明确标注使用旧版还是已切新版。
func (s *Service) JobStatuses() []JobStatus {
	out := make([]JobStatus, 0, len(s.jobs))
	for _, j := range s.jobs {
		out = append(out, j.status)
	}
	return out
}

// itoa 非负整数转十进制字符串（避免引入 strconv）。
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
