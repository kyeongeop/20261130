package detectionrules

import (
	"fmt"
	"strings"
	"sync"
)

type Service struct {
	mu    sync.Mutex
	store Store
}

func NewService(store Store) (*Service, error) {
	if store == nil {
		return nil, validationf("store is required")
	}
	if _, err := store.Load(); err != nil {
		return nil, err
	}
	return &Service{store: store}, nil
}

// Open creates a JSON file-backed service. The state file is created lazily.
func Open(path string) (*Service, error) {
	if strings.TrimSpace(path) == "" {
		return nil, validationf("state path is required")
	}
	return NewService(NewFileStore(path))
}

func (s *Service) CreateDraft(actor Actor, input RuleInput) (Rule, error) {
	if err := validateActor(actor); err != nil {
		return Rule{}, err
	}
	if err := requireRole(actor, RoleEditor); err != nil {
		return Rule{}, err
	}
	if err := validateInput(input); err != nil {
		return Rule{}, err
	}

	return s.mutate(func(state *State) (Rule, error) {
		ruleID := fmt.Sprintf("rule-%04d", state.NextRuleNumber)
		state.NextRuleNumber++
		version := RuleVersion{
			Number:      1,
			Name:        input.Name,
			Pattern:     input.Pattern,
			Description: input.Description,
			Status:      StatusDraft,
			CreatedBy:   actor.ID,
		}
		version.Transitions = append(
			version.Transitions,
			nextTransition(state, ActionCreateDraft, "", StatusDraft, actor),
		)
		rule := Rule{
			ID:             ruleID,
			CurrentVersion: 1,
			Versions:       []RuleVersion{version},
		}
		state.Rules = append(state.Rules, rule)
		return copyRule(rule), nil
	})
}

func (s *Service) UpdateDraft(
	actor Actor,
	ruleID string,
	versionNumber int,
	input RuleInput,
) (Rule, error) {
	if err := validateActor(actor); err != nil {
		return Rule{}, err
	}
	if err := requireRole(actor, RoleEditor); err != nil {
		return Rule{}, err
	}
	if err := validateInput(input); err != nil {
		return Rule{}, err
	}

	return s.mutate(func(state *State) (Rule, error) {
		rule, err := findRule(state, ruleID)
		if err != nil {
			return Rule{}, err
		}
		version, err := mutableVersion(rule, versionNumber)
		if err != nil {
			return Rule{}, err
		}
		if version.Status != StatusDraft {
			return Rule{}, fmt.Errorf(
				"%w: only draft versions can be edited, got %q",
				ErrInvalidState, version.Status,
			)
		}
		version.Name = input.Name
		version.Pattern = input.Pattern
		version.Description = input.Description
		version.Transitions = append(
			version.Transitions,
			nextTransition(state, ActionEditDraft, StatusDraft, StatusDraft, actor),
		)
		return copyRule(*rule), nil
	})
}

func (s *Service) SubmitForTest(
	actor Actor,
	ruleID string,
	versionNumber int,
) (Rule, error) {
	return s.advance(
		actor, ruleID, versionNumber, RoleEditor, StatusDraft,
		StatusPendingTest, ActionSubmitTest,
	)
}

func (s *Service) PassTest(
	actor Actor,
	ruleID string,
	versionNumber int,
) (Rule, error) {
	return s.advance(
		actor, ruleID, versionNumber, RoleTester, StatusPendingTest,
		StatusPendingApproval, ActionPassTest,
	)
}

func (s *Service) Approve(
	actor Actor,
	ruleID string,
	versionNumber int,
) (Rule, error) {
	return s.advance(
		actor, ruleID, versionNumber, RoleApprover, StatusPendingApproval,
		StatusGray, ActionApprove,
	)
}

func (s *Service) Publish(
	actor Actor,
	ruleID string,
	versionNumber int,
) (Rule, error) {
	return s.advance(
		actor, ruleID, versionNumber, RoleReleaseManager, StatusGray,
		StatusFormal, ActionPublish,
	)
}

func (s *Service) Withdraw(
	actor Actor,
	ruleID string,
	versionNumber int,
) (Rule, error) {
	if err := validateActor(actor); err != nil {
		return Rule{}, err
	}
	if err := requireRole(actor, RoleReleaseManager); err != nil {
		return Rule{}, err
	}
	return s.mutate(func(state *State) (Rule, error) {
		rule, err := findRule(state, ruleID)
		if err != nil {
			return Rule{}, err
		}
		version, err := currentVersionForStatus(rule, versionNumber)
		if err != nil {
			return Rule{}, err
		}
		if version.Status != StatusGray && version.Status != StatusFormal {
			return Rule{}, fmt.Errorf(
				"%w: only gray or formal versions can be withdrawn, got %q",
				ErrInvalidState, version.Status,
			)
		}
		from := version.Status
		version.Status = StatusWithdrawn
		version.Transitions = append(
			version.Transitions,
			nextTransition(state, ActionWithdraw, from, StatusWithdrawn, actor),
		)
		return copyRule(*rule), nil
	})
}

// CreateVersion starts a new draft version after a version has been published
// or withdrawn. Existing versions, including their content and history, are
// never modified.
func (s *Service) CreateVersion(
	actor Actor,
	ruleID string,
	baseVersion int,
	input RuleInput,
) (Rule, error) {
	if err := validateActor(actor); err != nil {
		return Rule{}, err
	}
	if err := requireRole(actor, RoleEditor); err != nil {
		return Rule{}, err
	}
	if err := validateInput(input); err != nil {
		return Rule{}, err
	}

	return s.mutate(func(state *State) (Rule, error) {
		rule, err := findRule(state, ruleID)
		if err != nil {
			return Rule{}, err
		}
		if baseVersion != rule.CurrentVersion {
			return Rule{}, fmt.Errorf(
				"%w: expected version %d, got %d",
				ErrStaleVersion, rule.CurrentVersion, baseVersion,
			)
		}
		current, ok := rule.Version(baseVersion)
		if !ok {
			return Rule{}, fmt.Errorf(
				"%w: %s version %d", ErrVersionNotFound, rule.ID, baseVersion,
			)
		}
		if current.Status != StatusFormal && current.Status != StatusWithdrawn {
			return Rule{}, fmt.Errorf(
				"%w: a new version can only follow formal or withdrawn status, got %q",
				ErrInvalidState, current.Status,
			)
		}

		number := baseVersion + 1
		version := RuleVersion{
			Number:      number,
			Name:        input.Name,
			Pattern:     input.Pattern,
			Description: input.Description,
			Status:      StatusDraft,
			CreatedBy:   actor.ID,
		}
		version.Transitions = append(
			version.Transitions,
			nextTransition(
				state, ActionCreateVersion, current.Status, StatusDraft, actor,
			),
		)
		rule.Versions = append(rule.Versions, version)
		rule.CurrentVersion = number
		return copyRule(*rule), nil
	})
}

func (s *Service) CreateNextVersion(
	actor Actor,
	ruleID string,
	baseVersion int,
	input RuleInput,
) (Rule, error) {
	return s.CreateVersion(actor, ruleID, baseVersion, input)
}

func (s *Service) GetRule(ruleID string) (Rule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.store.Load()
	if err != nil {
		return Rule{}, err
	}
	rule, err := findRule(&state, ruleID)
	if err != nil {
		return Rule{}, err
	}
	return copyRule(*rule), nil
}

func (s *Service) ListRules() ([]Rule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.store.Load()
	if err != nil {
		return nil, err
	}
	return copyRules(state.Rules), nil
}

func (s *Service) advance(
	actor Actor,
	ruleID string,
	versionNumber int,
	requiredRole Role,
	from Status,
	to Status,
	action Action,
) (Rule, error) {
	if err := validateActor(actor); err != nil {
		return Rule{}, err
	}
	if err := requireRole(actor, requiredRole); err != nil {
		return Rule{}, err
	}
	return s.mutate(func(state *State) (Rule, error) {
		rule, err := findRule(state, ruleID)
		if err != nil {
			return Rule{}, err
		}
		version, err := currentVersion(rule, versionNumber)
		if err != nil {
			return Rule{}, err
		}
		if version.Status != from {
			return Rule{}, fmt.Errorf(
				"%w: %s requires status %q, got %q",
				ErrInvalidState, action, from, version.Status,
			)
		}
		version.Status = to
		version.Transitions = append(
			version.Transitions,
			nextTransition(state, action, from, to, actor),
		)
		return copyRule(*rule), nil
	})
}

func (s *Service) mutate(
	apply func(*State) (Rule, error),
) (Rule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state, err := s.store.Load()
	if err != nil {
		return Rule{}, err
	}
	rule, err := apply(&state)
	if err != nil {
		return Rule{}, err
	}
	if err := validateState(state); err != nil {
		return Rule{}, err
	}
	if err := s.store.Save(state); err != nil {
		return Rule{}, err
	}
	return rule, nil
}

func findRule(state *State, ruleID string) (*Rule, error) {
	for index := range state.Rules {
		if state.Rules[index].ID == ruleID {
			return &state.Rules[index], nil
		}
	}
	return nil, fmt.Errorf("%w: %q", ErrRuleNotFound, ruleID)
}

func currentVersion(rule *Rule, number int) (*RuleVersion, error) {
	version, err := currentVersionForStatus(rule, number)
	if err != nil {
		return nil, err
	}
	if version.Status == StatusFormal || version.Status == StatusWithdrawn {
		return nil, fmt.Errorf(
			"%w: %s version %d", ErrImmutableVersion, rule.ID, number,
		)
	}
	return version, nil
}

func currentVersionForStatus(rule *Rule, number int) (*RuleVersion, error) {
	if number != rule.CurrentVersion {
		if version, ok := rule.Version(number); ok &&
			(version.Status == StatusFormal ||
				version.Status == StatusWithdrawn) {
			return nil, fmt.Errorf(
				"%w: %s version %d", ErrImmutableVersion, rule.ID, number,
			)
		}
		return nil, fmt.Errorf(
			"%w: expected version %d, got %d",
			ErrStaleVersion, rule.CurrentVersion, number,
		)
	}
	for index := range rule.Versions {
		version := &rule.Versions[index]
		if version.Number == number {
			return version, nil
		}
	}
	return nil, fmt.Errorf(
		"%w: %s version %d", ErrVersionNotFound, rule.ID, number,
	)
}

func mutableVersion(rule *Rule, number int) (*RuleVersion, error) {
	version, err := currentVersionForStatus(rule, number)
	if err != nil {
		return nil, err
	}
	if version.Status == StatusFormal || version.Status == StatusWithdrawn {
		return nil, fmt.Errorf(
			"%w: %s version %d", ErrImmutableVersion, rule.ID, number,
		)
	}
	return version, nil
}

func nextTransition(
	state *State,
	action Action,
	from Status,
	to Status,
	actor Actor,
) Transition {
	transition := Transition{
		Sequence: state.NextSequence,
		Action:   action,
		From:     from,
		To:       to,
		ActorID:  actor.ID,
		Role:     actor.Role,
	}
	state.NextSequence++
	return transition
}
