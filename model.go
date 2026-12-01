package detectionrules

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var (
	ErrValidation       = errors.New("validation failed")
	ErrRuleNotFound     = errors.New("rule not found")
	ErrVersionNotFound  = errors.New("rule version not found")
	ErrForbidden        = errors.New("operation not allowed for actor")
	ErrInvalidState     = errors.New("invalid rule state")
	ErrStaleVersion     = errors.New("rule version is stale")
	ErrImmutableVersion = errors.New("published rule version is immutable")
)

// Status is the lifecycle state of one rule version.
type Status string

const (
	StatusDraft           Status = "draft"
	StatusPendingTest     Status = "pending_test"
	StatusPendingApproval Status = "pending_approval"
	StatusGray            Status = "gray"
	StatusFormal          Status = "formal"
	StatusWithdrawn       Status = "withdrawn"

	// Compatibility aliases for the common canary/published terminology.
	StatusCanary    = StatusGray
	StatusPublished = StatusFormal
)

func (s Status) Label() string {
	switch s {
	case StatusDraft:
		return "草稿"
	case StatusPendingTest:
		return "待测试"
	case StatusPendingApproval:
		return "待审批"
	case StatusGray:
		return "灰度"
	case StatusFormal:
		return "正式"
	case StatusWithdrawn:
		return "撤回"
	default:
		return string(s)
	}
}

func (s Status) valid() bool {
	switch s {
	case StatusDraft, StatusPendingTest, StatusPendingApproval,
		StatusGray, StatusFormal, StatusWithdrawn:
		return true
	default:
		return false
	}
}

// Role identifies the responsibility under which an actor performs an action.
type Role string

const (
	RoleEditor         Role = "editor"
	RoleTester         Role = "tester"
	RoleApprover       Role = "approver"
	RoleReleaseManager Role = "release_manager"

	RoleReleaser = RoleReleaseManager
)

func (r Role) valid() bool {
	switch r {
	case RoleEditor, RoleTester, RoleApprover, RoleReleaseManager:
		return true
	default:
		return false
	}
}

type Actor struct {
	ID   string `json:"id"`
	Role Role   `json:"role"`
}

type Action string

const (
	ActionCreateDraft   Action = "create_draft"
	ActionEditDraft     Action = "edit_draft"
	ActionSubmitTest    Action = "submit_test"
	ActionPassTest      Action = "pass_test"
	ActionApprove       Action = "approve"
	ActionPublish       Action = "publish"
	ActionWithdraw      Action = "withdraw"
	ActionCreateVersion Action = "create_version"
)

type Transition struct {
	Sequence int    `json:"sequence"`
	Action   Action `json:"action"`
	From     Status `json:"from"`
	To       Status `json:"to"`
	ActorID  string `json:"actor_id"`
	Role     Role   `json:"role"`
}

type RuleInput struct {
	Name        string `json:"name"`
	Pattern     string `json:"pattern"`
	Description string `json:"description,omitempty"`
}

type RuleVersion struct {
	Number      int          `json:"version"`
	Name        string       `json:"name"`
	Pattern     string       `json:"pattern"`
	Description string       `json:"description,omitempty"`
	Status      Status       `json:"status"`
	CreatedBy   string       `json:"created_by"`
	Transitions []Transition `json:"transitions"`
}

type Rule struct {
	ID             string        `json:"id"`
	CurrentVersion int           `json:"current_version"`
	Versions       []RuleVersion `json:"versions"`
}

func (r Rule) Latest() (RuleVersion, bool) {
	if len(r.Versions) == 0 {
		return RuleVersion{}, false
	}
	return r.Versions[len(r.Versions)-1], true
}

func (r Rule) Version(number int) (RuleVersion, bool) {
	for _, version := range r.Versions {
		if version.Number == number {
			return version, true
		}
	}
	return RuleVersion{}, false
}

func validationf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrValidation, fmt.Sprintf(format, args...))
}

func validateActor(actor Actor) error {
	if strings.TrimSpace(actor.ID) == "" {
		return validationf("actor id is required")
	}
	if !actor.Role.valid() {
		return validationf("unknown actor role %q", actor.Role)
	}
	return nil
}

func requireRole(actor Actor, role Role) error {
	if actor.Role != role {
		return fmt.Errorf("%w: role %q is required, got %q", ErrForbidden, role, actor.Role)
	}
	return nil
}

func validateInput(input RuleInput) error {
	if strings.TrimSpace(input.Name) == "" {
		return validationf("rule name is required")
	}
	if input.Pattern == "" {
		return validationf("rule pattern is required")
	}
	if _, err := regexp.Compile(input.Pattern); err != nil {
		return validationf("invalid rule pattern: %v", err)
	}
	return nil
}
