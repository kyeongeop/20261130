package task

import (
	"errors"

	"logmasking/internal/masking"
	"logmasking/internal/policy"
)

var ErrRuleSetLocked = errors.New("task: rule set is locked after tenant binding")

type Task struct {
	id       string
	tenantID string
	policy   policy.TenantPolicy
	masker   *masking.Masker
	lines    []string
	masked   int
}

func New(id string, tenant policy.TenantPolicy) *Task {
	return &Task{
		id:       id,
		tenantID: tenant.TenantID,
		policy:   tenant,
		masker:   masking.New(tenant),
	}
}

func (bound *Task) ID() string {
	return bound.id
}

func (bound *Task) TenantID() string {
	return bound.tenantID
}

func (bound *Task) Policy() policy.TenantPolicy {
	return bound.policy
}

func (bound *Task) Rebind(tenant policy.TenantPolicy) error {
	return ErrRuleSetLocked
}

func (bound *Task) AddLine(line string) (bool, error) {
	maskedLine, changed, err := bound.masker.MaskLine(line)
	if err != nil {
		return false, err
	}
	bound.lines = append(bound.lines, maskedLine)
	if changed {
		bound.masked++
	}
	return changed, nil
}

func (bound *Task) Lines() []string {
	exported := make([]string, len(bound.lines))
	copy(exported, bound.lines)
	return exported
}

func (bound *Task) MaskedCount() int {
	return bound.masked
}
