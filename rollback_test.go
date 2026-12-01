package desens

import (
	"os"
	"testing"
)

func TestRollbackRestoresPreviousVersion(t *testing.T) {
	svc, store, _ := setupService(t)
	mustActivate(t, svc, "v1", "alice")
	mustActivate(t, svc, "v2", "bob")

	got, err := svc.Rollback("carol", PolicyKeepOld)
	if err != nil {
		t.Fatal(err)
	}
	if got != "v1" || svc.ActiveVersion() != "v1" {
		t.Fatalf("rollback target = %q, active = %q", got, svc.ActiveVersion())
	}

	entries, err := store.ListAudit()
	if err != nil {
		t.Fatal(err)
	}
	last := entries[len(entries)-1]
	if last.Action != ActionRollback || last.Version != "v1" ||
		last.Operator != "carol" || last.Time != "2026-12-01T12:00:00+08:00" ||
		last.PrevVersion != "v2" {
		t.Fatalf("rollback entry = %+v", last)
	}
}

func TestRollbackWithoutHistoryFails(t *testing.T) {
	svc, _, _ := setupService(t)
	if _, err := svc.Rollback("carol", PolicyKeepOld); err == nil {
		t.Fatal("expected error when nothing to roll back to")
	}
	mustActivate(t, svc, "v1", "alice")
	if _, err := svc.Rollback("carol", PolicyKeepOld); err == nil {
		t.Fatal("expected error with only one activation")
	}
}

func TestRollbackOnlyAffectsNewJobs(t *testing.T) {
	svc, _, _ := setupService(t)
	mustActivate(t, svc, "v1", "alice")
	mustActivate(t, svc, "v2", "bob")

	dir := t.TempDir()
	in := writeLogFile(t, dir, "in.log",
		[]string{`{"phone":"13800001234","trace_id":"abc-123","msg":"x"}`})
	old := svc.StartJob("job-inflight", in)

	if _, err := svc.Rollback("carol", PolicyKeepOld); err != nil {
		t.Fatal(err)
	}

	statuses := svc.JobStatuses()
	if len(statuses) != 1 {
		t.Fatalf("statuses = %d", len(statuses))
	}
	st := statuses[0]
	if st.Version != old.Version || !st.UsingOld || st.Switched {
		t.Fatalf("in-flight status = %+v", st)
	}

	newJob := svc.StartJob("job-new", in)
	if newJob.Version != "v1" || newJob.UsingOld {
		t.Fatalf("new job status = %+v", newJob)
	}
}

func TestRollbackSwitchNewPolicy(t *testing.T) {
	svc, _, _ := setupService(t)
	mustActivate(t, svc, "v1", "alice")
	mustActivate(t, svc, "v2", "bob")

	dir := t.TempDir()
	in := writeLogFile(t, dir, "in.log", []string{`{"phone":"13800001234"}`})
	svc.StartJob("job-inflight", in)

	if _, err := svc.Rollback("carol", PolicySwitchNew); err != nil {
		t.Fatal(err)
	}
	st := svc.JobStatuses()[0]
	if st.Version != "v1" || !st.Switched || st.UsingOld {
		t.Fatalf("switched status = %+v", st)
	}
}

func TestDroppedDiagnosticFieldRestoredAfterRollback(t *testing.T) {
	svc, _, _ := setupService(t)
	mustActivate(t, svc, "v1", "alice")
	mustActivate(t, svc, "v2", "bob")

	dir := t.TempDir()
	in := writeLogFile(t, dir, "in.log", []string{
		`{"phone":"13800001234","trace_id":"abc-123","id_card":"110101199003077890"}`,
	})

	// v2 规则下处理：trace_id 被误删。
	svc.StartJob("job-v2", in)
	outV2 := dir + "/out-v2.log"
	if err := svc.ProcessJob("job-v2", outV2); err != nil {
		t.Fatal(err)
	}
	recs := readJSONLines(t, outV2)
	if _, ok := recs[0]["trace_id"]; ok {
		t.Fatal("v2 should drop trace_id")
	}

	// 回滚后新任务使用 v1：trace_id 保留，手机号脱敏，身份证保留末 4 位。
	if _, err := svc.Rollback("carol", PolicyKeepOld); err != nil {
		t.Fatal(err)
	}
	svc.StartJob("job-v1", in)
	outV1 := dir + "/out-v1.log"
	if err := svc.ProcessJob("job-v1", outV1); err != nil {
		t.Fatal(err)
	}
	recs = readJSONLines(t, outV1)
	if recs[0]["trace_id"] != "abc-123" {
		t.Fatalf("trace_id lost after rollback: %v", recs[0])
	}
	if recs[0]["phone"] != "***" {
		t.Fatalf("phone = %v", recs[0]["phone"])
	}
	if recs[0]["id_card"] != "**************7890" {
		t.Fatalf("id_card = %v", recs[0]["id_card"])
	}

	// 已完成任务不受回滚影响。
	for _, st := range svc.JobStatuses() {
		if st.JobID == "job-v2" && (!st.Done || st.UsingOld) {
			t.Fatalf("done job status = %+v", st)
		}
	}
}

func TestNonJSONLinePreserved(t *testing.T) {
	svc, _, _ := setupService(t)
	mustActivate(t, svc, "v1", "alice")
	dir := t.TempDir()
	in := writeLogFile(t, dir, "in.log", []string{"plain text line"})
	svc.StartJob("job-plain", in)
	out := dir + "/out.log"
	if err := svc.ProcessJob("job-plain", out); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "plain text line\n" {
		t.Fatalf("output = %q", string(data))
	}
}

func mustActivate(t *testing.T, svc *Service, version, operator string) {
	t.Helper()
	if err := svc.Activate(version, operator); err != nil {
		t.Fatal(err)
	}
}
