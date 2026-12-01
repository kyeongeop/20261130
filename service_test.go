package detectionrules

import (
	"errors"
	"path/filepath"
	"testing"
)

func newTestService(t *testing.T) (*Service, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state", "rules.json")
	service, err := Open(path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	return service, path
}

func testActor(id string, role Role) Actor {
	return Actor{ID: id, Role: role}
}

func requireErrorIs(t *testing.T, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("error = %v, want errors.Is(_, %v)", err, target)
	}
}

func requireStatus(t *testing.T, rule Rule, want Status) {
	t.Helper()
	latest, ok := rule.Latest()
	if !ok {
		t.Fatal("rule has no latest version")
	}
	if latest.Status != want {
		t.Fatalf("status = %q, want %q", latest.Status, want)
	}
}

func createRule(t *testing.T, service *Service) (Rule, Actor) {
	t.Helper()
	editor := testActor("alice", RoleEditor)
	rule, err := service.CreateDraft(editor, RuleInput{
		Name:        "credential access",
		Pattern:     `(?i)password\s*=`,
		Description: "Detects literal password assignment",
	})
	if err != nil {
		t.Fatalf("CreateDraft() error = %v", err)
	}
	return rule, editor
}

func moveToFormal(t *testing.T, service *Service, rule Rule) Rule {
	t.Helper()
	tester := testActor("bob", RoleTester)
	approver := testActor("carol", RoleApprover)
	releaser := testActor("dave", RoleReleaseManager)
	editor := testActor("alice", RoleEditor)
	version := rule.CurrentVersion

	rule, err := service.SubmitForTest(editor, rule.ID, version)
	if err != nil {
		t.Fatalf("SubmitForTest() error = %v", err)
	}
	rule, err = service.PassTest(tester, rule.ID, version)
	if err != nil {
		t.Fatalf("PassTest() error = %v", err)
	}
	rule, err = service.Approve(approver, rule.ID, version)
	if err != nil {
		t.Fatalf("Approve() error = %v", err)
	}
	rule, err = service.Publish(releaser, rule.ID, version)
	if err != nil {
		t.Fatalf("Publish() error = %v", err)
	}
	return rule
}

func TestRuleLifecycleEnforcesRolesAndOrder(t *testing.T) {
	service, _ := newTestService(t)
	rule, editor := createRule(t, service)
	version := rule.CurrentVersion

	_, err := service.CreateDraft(
		testActor("mallory", RoleTester),
		RuleInput{Name: "unauthorized", Pattern: "unauthorized"},
	)
	requireErrorIs(t, err, ErrForbidden)
	requireStatus(t, rule, StatusDraft)
	if got := rule.Versions[0].Status.Label(); got != "草稿" {
		t.Fatalf("draft label = %q, want 草稿", got)
	}
	if len(rule.Versions[0].Transitions) != 1 {
		t.Fatalf("draft history length = %d, want 1", len(rule.Versions[0].Transitions))
	}

	_, err = service.SubmitForTest(testActor("mallory", RoleTester), rule.ID, version)
	requireErrorIs(t, err, ErrForbidden)
	_, err = service.UpdateDraft(testActor("mallory", RoleApprover), rule.ID, version, RuleInput{
		Name: "changed", Pattern: "changed",
	})
	requireErrorIs(t, err, ErrForbidden)

	rule, err = service.SubmitForTest(editor, rule.ID, version)
	if err != nil {
		t.Fatalf("SubmitForTest() error = %v", err)
	}
	requireStatus(t, rule, StatusPendingTest)

	_, err = service.UpdateDraft(editor, rule.ID, version, RuleInput{
		Name: "late edit", Pattern: "late",
	})
	requireErrorIs(t, err, ErrInvalidState)
	_, err = service.PassTest(editor, rule.ID, version)
	requireErrorIs(t, err, ErrForbidden)

	tester := testActor("bob", RoleTester)
	rule, err = service.PassTest(tester, rule.ID, version)
	if err != nil {
		t.Fatalf("PassTest() error = %v", err)
	}
	requireStatus(t, rule, StatusPendingApproval)

	_, err = service.Approve(tester, rule.ID, version)
	requireErrorIs(t, err, ErrForbidden)
	approver := testActor("carol", RoleApprover)
	rule, err = service.Approve(approver, rule.ID, version)
	if err != nil {
		t.Fatalf("Approve() error = %v", err)
	}
	requireStatus(t, rule, StatusGray)

	_, err = service.Publish(approver, rule.ID, version)
	requireErrorIs(t, err, ErrForbidden)
	releaser := testActor("dave", RoleReleaseManager)
	rule, err = service.Publish(releaser, rule.ID, version)
	if err != nil {
		t.Fatalf("Publish() error = %v", err)
	}
	requireStatus(t, rule, StatusFormal)

	latest := rule.Versions[0]
	if len(latest.Transitions) != 5 {
		t.Fatalf("history length = %d, want 5", len(latest.Transitions))
	}
	wantRoles := []Role{
		RoleEditor, RoleEditor, RoleTester, RoleApprover, RoleReleaseManager,
	}
	for index, want := range wantRoles {
		if got := latest.Transitions[index].Role; got != want {
			t.Fatalf("transition %d role = %q, want %q", index, got, want)
		}
	}
}

func TestInvalidTransitionsAreRejected(t *testing.T) {
	service, _ := newTestService(t)
	rule, editor := createRule(t, service)
	version := rule.CurrentVersion
	tester := testActor("bob", RoleTester)
	approver := testActor("carol", RoleApprover)
	releaser := testActor("dave", RoleReleaseManager)

	_, err := service.PassTest(tester, rule.ID, version)
	requireErrorIs(t, err, ErrInvalidState)
	_, err = service.Approve(approver, rule.ID, version)
	requireErrorIs(t, err, ErrInvalidState)
	_, err = service.Publish(releaser, rule.ID, version)
	requireErrorIs(t, err, ErrInvalidState)
	_, err = service.Withdraw(releaser, rule.ID, version)
	requireErrorIs(t, err, ErrInvalidState)

	if _, err := service.SubmitForTest(editor, rule.ID, version+1); !errors.Is(err, ErrStaleVersion) {
		t.Fatalf("stale submit error = %v, want ErrStaleVersion", err)
	}
}

func TestPublishedVersionCannotBeEditedOrMoved(t *testing.T) {
	service, _ := newTestService(t)
	rule, editor := createRule(t, service)
	rule = moveToFormal(t, service, rule)
	version := rule.CurrentVersion

	_, err := service.UpdateDraft(editor, rule.ID, version, RuleInput{
		Name: "rewrite", Pattern: "rewrite",
	})
	requireErrorIs(t, err, ErrImmutableVersion)
	_, err = service.SubmitForTest(editor, rule.ID, version)
	requireErrorIs(t, err, ErrImmutableVersion)
	_, err = service.PassTest(testActor("bob", RoleTester), rule.ID, version)
	requireErrorIs(t, err, ErrImmutableVersion)
}
