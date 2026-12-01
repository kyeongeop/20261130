package rotation

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"time"
)

func elapsed(start time.Time) int64 {
	return time.Since(start).Milliseconds()
}

func (r *Runner) prepare(ctx context.Context, report *RehearsalReport, store *guardedStore, config ServiceConfig, ref SecretRef) bool {
	start := time.Now()
	location := "namespace/" + ref.Namespace + "/config/" + config.ConfigName
	err := store.CopyServiceConfig(ctx, config, ref.Namespace)
	if err != nil {
		r.recordStep(report, StepResult{
			Step:       StepPrepare,
			Status:     StatusFailed,
			Location:   location,
			Message:    err.Error(),
			DurationMS: elapsed(start),
		})
		r.recordFailure(report, Failure{
			Step:     StepPrepare,
			Location: location,
			Resource: ref.String(),
			Message:  err.Error(),
		})
		return false
	}
	r.recordStep(report, StepResult{
		Step:       StepPrepare,
		Status:     StatusPassed,
		Location:   location,
		Message:    "service configuration copied; rehearsal baseline is synthetic",
		DurationMS: elapsed(start),
	})
	return true
}

func (r *Runner) read(ctx context.Context, report *RehearsalReport, store *guardedStore, ref SecretRef, allowed bool) (SecretVersion, bool) {
	start := time.Now()
	if !allowed {
		r.permissionFailure(report, StepRead, PermissionRead, ref, start)
		return SecretVersion{}, false
	}
	version, err := store.ReadSecret(ctx, ref)
	if err != nil {
		r.operationFailure(report, StepRead, PermissionRead, ref, err, start)
		return SecretVersion{}, false
	}
	r.recordStep(report, StepResult{
		Step:       StepRead,
		Status:     StatusPassed,
		Permission: PermissionRead,
		Location:   ref.String(),
		Message:    fmt.Sprintf("read rehearsal secret version %d", version.Version),
		DurationMS: elapsed(start),
	})
	return version, true
}

func (r *Runner) write(ctx context.Context, report *RehearsalReport, store *guardedStore, ref SecretRef, allowed bool) bool {
	start := time.Now()
	if !allowed {
		r.permissionFailure(report, StepWrite, PermissionWrite, ref, start)
		return false
	}
	candidate := make([]byte, 32)
	if _, err := rand.Read(candidate); err != nil {
		r.operationFailure(report, StepWrite, PermissionWrite, ref, fmt.Errorf("generate candidate secret: %w", err), start)
		return false
	}
	version, err := store.WriteSecret(ctx, ref, candidate)
	if err != nil {
		r.operationFailure(report, StepWrite, PermissionWrite, ref, err, start)
		return false
	}
	r.recordStep(report, StepResult{
		Step:       StepWrite,
		Status:     StatusPassed,
		Permission: PermissionWrite,
		Location:   ref.String(),
		Message:    fmt.Sprintf("wrote rehearsal secret version %d", version.Version),
		DurationMS: elapsed(start),
	})
	return true
}

func (r *Runner) derive(ctx context.Context, report *RehearsalReport, store *guardedStore, ref SecretRef, allowed, writeOK bool) bool {
	start := time.Now()
	if !allowed {
		r.permissionFailure(report, StepDerive, PermissionDerive, ref, start)
		return false
	}
	if !writeOK {
		r.skip(report, StepDerive, PermissionDerive, ref, "write step did not produce a candidate secret", start)
		return false
	}
	version, err := store.DeriveKey(ctx, ref, []byte("keyrotation/rehearsal/derive"))
	if err != nil {
		r.operationFailure(report, StepDerive, PermissionDerive, ref, err, start)
		return false
	}
	r.recordStep(report, StepResult{
		Step:       StepDerive,
		Status:     StatusPassed,
		Permission: PermissionDerive,
		Location:   ref.String(),
		Message:    fmt.Sprintf("derived and staged key version %d", version.Version),
		DurationMS: elapsed(start),
	})
	return true
}

func (r *Runner) rollback(ctx context.Context, report *RehearsalReport, store *guardedStore, ref SecretRef, allowed bool, baseline SecretVersion, readOK, deriveOK bool) {
	start := time.Now()
	if !allowed {
		r.permissionFailure(report, StepRollback, PermissionRollback, ref, start)
		return
	}
	baselineVersion := 1
	if readOK {
		baselineVersion = baseline.Version
	}
	restored, err := store.RollbackSecret(ctx, ref, baselineVersion)
	if err != nil {
		r.operationFailure(report, StepRollback, PermissionRollback, ref, err, start)
		return
	}
	if readOK && !bytes.Equal(restored.Data, baseline.Data) {
		r.operationFailure(report, StepRollback, PermissionRollback, ref, errors.New("rollback content does not match the baseline"), start)
		return
	}
	message := fmt.Sprintf("restored baseline version %d", baselineVersion)
	if !readOK {
		message += " (read unavailable; content not verified)"
	}
	if deriveOK {
		message += "; derived key discarded"
	}
	r.recordStep(report, StepResult{
		Step:       StepRollback,
		Status:     StatusPassed,
		Permission: PermissionRollback,
		Location:   ref.String(),
		Message:    message,
		DurationMS: elapsed(start),
	})
}

func (r *Runner) cleanup(ctx context.Context, report *RehearsalReport, store *guardedStore, namespace string) {
	start := time.Now()
	location := "namespace/" + namespace
	if err := store.DeleteNamespace(context.WithoutCancel(ctx), namespace); err != nil {
		r.recordStep(report, StepResult{
			Step:       StepCleanup,
			Status:     StatusFailed,
			Location:   location,
			Message:    err.Error(),
			DurationMS: elapsed(start),
		})
		r.recordFailure(report, Failure{
			Step:     StepCleanup,
			Location: location,
			Resource: location,
			Message:  err.Error(),
		})
		return
	}
	r.recordStep(report, StepResult{
		Step:       StepCleanup,
		Status:     StatusPassed,
		Location:   location,
		Message:    "temporary namespace deleted",
		DurationMS: elapsed(start),
	})
}

func (r *Runner) permissionFailure(report *RehearsalReport, step Step, permission string, ref SecretRef, start time.Time) {
	location := ref.String() + "/operation/" + string(step)
	message := "missing permission " + permission
	r.recordStep(report, StepResult{
		Step:       step,
		Status:     StatusFailed,
		Permission: permission,
		Location:   location,
		Message:    message,
		DurationMS: elapsed(start),
	})
	r.recordFailure(report, Failure{
		Step:       step,
		Location:   location,
		Resource:   ref.String(),
		Permission: permission,
		Message:    message,
	})
}

func (r *Runner) operationFailure(report *RehearsalReport, step Step, permission string, ref SecretRef, err error, start time.Time) {
	location := ref.String() + "/operation/" + string(step)
	r.recordStep(report, StepResult{
		Step:       step,
		Status:     StatusFailed,
		Permission: permission,
		Location:   location,
		Message:    err.Error(),
		DurationMS: elapsed(start),
	})
	r.recordFailure(report, Failure{
		Step:       step,
		Location:   location,
		Resource:   ref.String(),
		Permission: permission,
		Message:    err.Error(),
	})
}

func (r *Runner) skip(report *RehearsalReport, step Step, permission string, ref SecretRef, message string, start time.Time) {
	r.recordStep(report, StepResult{
		Step:       step,
		Status:     StatusSkipped,
		Permission: permission,
		Location:   ref.String(),
		Message:    message,
		DurationMS: elapsed(start),
	})
}

func (r *Runner) recordStep(report *RehearsalReport, result StepResult) {
	report.Steps = append(report.Steps, result)
}
