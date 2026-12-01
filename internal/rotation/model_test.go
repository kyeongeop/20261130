package rotation

import "testing"

func TestCanAutoRollbackBoundary(t *testing.T) {
	safe := []Stage{StageGenerate, StageDualWrite, StageRollout, StageVerifyAll, StageRevokeRead}
	for _, stage := range safe {
		if !CanAutoRollback(stage) {
			t.Fatalf("stage %s must allow automatic rollback", stage)
		}
	}
	blocked := []Stage{StageDestroyOld, StageComplete}
	for _, stage := range blocked {
		if CanAutoRollback(stage) {
			t.Fatalf("stage %s must block automatic rollback", stage)
		}
	}
}

func TestPreviousStage(t *testing.T) {
	if previousStage(StageGenerate) != "" {
		t.Fatal("initial stage should roll back to empty stage")
	}
	if previousStage(StageRollout) != StageDualWrite {
		t.Fatalf("rollout should return to dual_write")
	}
	if previousStage(StageDestroyOld) != StageRevokeRead {
		t.Fatalf("destroy should return to revoke")
	}
}

func TestGenerateKeyMaterial(t *testing.T) {
	first, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	second, err := GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != KeySize || len(second) != KeySize {
		t.Fatalf("key size = %d/%d, want %d", len(first), len(second), KeySize)
	}
	if string(first) == string(second) {
		t.Fatal("generated keys must differ")
	}
	if err := validateKey(first); err != nil {
		t.Fatalf("valid key rejected: %v", err)
	}
	if err := validateKey(append([]byte(nil), first[:7]...)); err == nil {
		t.Fatal("truncated key must be rejected")
	}
}
