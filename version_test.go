package detectionrules

import (
	"errors"
	"testing"
)

func TestPublishedChangesCreateIsolatedVersion(t *testing.T) {
	service, _ := newTestService(t)
	rule, editor := createRule(t, service)
	rule = moveToFormal(t, service, rule)
	oldVersion := rule.Versions[0]

	_, err := service.CreateVersion(
		testActor("mallory", RoleApprover), rule.ID, oldVersion.Number,
		RuleInput{Name: "v2", Pattern: "v2"},
	)
	requireErrorIs(t, err, ErrForbidden)
	_, err = service.CreateVersion(editor, rule.ID, 0, RuleInput{
		Name: "v2", Pattern: "v2",
	})
	requireErrorIs(t, err, ErrStaleVersion)

	rule, err = service.CreateVersion(editor, rule.ID, 1, RuleInput{
		Name:        "credential access v2",
		Pattern:     `(?i)passwd\s*=`,
		Description: "Narrower expression",
	})
	if err != nil {
		t.Fatalf("CreateVersion() error = %v", err)
	}
	if rule.CurrentVersion != 2 || len(rule.Versions) != 2 {
		t.Fatalf(
			"versions = %d, current = %d; want 2, 2",
			len(rule.Versions), rule.CurrentVersion,
		)
	}

	preserved := rule.Versions[0]
	if preserved.Status != StatusFormal || preserved.Pattern != oldVersion.Pattern {
		t.Fatalf("published version changed: %+v", preserved)
	}
	if len(preserved.Transitions) != len(oldVersion.Transitions) {
		t.Fatalf("published history changed: %+v", preserved)
	}
	if latest := rule.Versions[1]; latest.Status != StatusDraft ||
		latest.Pattern != `(?i)passwd\s*=` {
		t.Fatalf("new version = %+v, want draft with new pattern", latest)
	}

	_, err = service.UpdateDraft(editor, rule.ID, 1, RuleInput{
		Name: "rewrite history", Pattern: "rewrite",
	})
	requireErrorIs(t, err, ErrImmutableVersion)
	_, err = service.CreateVersion(editor, rule.ID, 2, RuleInput{
		Name: "premature v3", Pattern: "v3",
	})
	requireErrorIs(t, err, ErrInvalidState)

	rule, err = service.UpdateDraft(editor, rule.ID, 2, RuleInput{
		Name:    "credential access v2",
		Pattern: `(?i)passwd\s*=`,
	})
	if err != nil {
		t.Fatalf("UpdateDraft(v2) error = %v", err)
	}
	if got := len(rule.Versions[1].Transitions); got != 2 {
		t.Fatalf("v2 history length = %d, want 2", got)
	}
}

func TestWithdrawnVersionCanBeReplacedButNotRewritten(t *testing.T) {
	service, _ := newTestService(t)
	rule, editor := createRule(t, service)
	rule = moveToFormal(t, service, rule)
	releaser := testActor("dave", RoleReleaseManager)

	_, err := service.Withdraw(testActor("carol", RoleApprover), rule.ID, 1)
	requireErrorIs(t, err, ErrForbidden)
	rule, err = service.Withdraw(releaser, rule.ID, 1)
	if err != nil {
		t.Fatalf("Withdraw() error = %v", err)
	}
	requireStatus(t, rule, StatusWithdrawn)
	if rule.Versions[0].Transitions[len(rule.Versions[0].Transitions)-1].Action !=
		ActionWithdraw {
		t.Fatal("withdraw action was not appended to history")
	}

	_, err = service.UpdateDraft(editor, rule.ID, 1, RuleInput{
		Name: "direct rewrite", Pattern: "direct",
	})
	requireErrorIs(t, err, ErrImmutableVersion)
	_, err = service.Withdraw(releaser, rule.ID, 1)
	requireErrorIs(t, err, ErrInvalidState)

	rule, err = service.CreateVersion(editor, rule.ID, 1, RuleInput{
		Name:    "replacement",
		Pattern: "replacement",
	})
	if err != nil {
		t.Fatalf("CreateVersion() after withdraw error = %v", err)
	}
	if rule.CurrentVersion != 2 {
		t.Fatalf("current version = %d, want 2", rule.CurrentVersion)
	}
	if rule.Versions[0].Status != StatusWithdrawn {
		t.Fatalf("withdrawn status = %q, want %q",
			rule.Versions[0].Status, StatusWithdrawn)
	}
}

func TestInputValidation(t *testing.T) {
	service, _ := newTestService(t)
	editor := testActor("alice", RoleEditor)

	_, err := service.CreateDraft(editor, RuleInput{Name: " ", Pattern: "ok"})
	requireErrorIs(t, err, ErrValidation)
	_, err = service.CreateDraft(editor, RuleInput{Name: "rule", Pattern: "("})
	requireErrorIs(t, err, ErrValidation)

	rule, err := service.CreateDraft(editor, RuleInput{Name: "rule", Pattern: "ok"})
	if err != nil {
		t.Fatalf("CreateDraft() error = %v", err)
	}
	_, err = service.UpdateDraft(editor, rule.ID, 1, RuleInput{
		Name: "rule", Pattern: "[",
	})
	requireErrorIs(t, err, ErrValidation)
	if _, err := service.SubmitForTest(
		testActor("", RoleEditor), rule.ID, 1,
	); !errors.Is(err, ErrValidation) {
		t.Fatalf("empty actor error = %v, want ErrValidation", err)
	}
}
