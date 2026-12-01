package rotation

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

const rehearsalIDBytes = 12

// Runner executes dry-run rotations. It intentionally has no production audit
// writer: rehearsal results are returned to the caller and are never committed
// to the production audit trail.
type Runner struct {
	Store      SecretStore
	Authorizer Authorizer
	Now        func() time.Time
	NewID      func() (string, error)
}

func NewRunner(store SecretStore) *Runner {
	return &Runner{Store: store}
}

func (r *Runner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now().UTC()
}

func (r *Runner) newID() (string, error) {
	if r.NewID != nil {
		return r.NewID()
	}
	raw := make([]byte, rehearsalIDBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate rehearsal id: %w", err)
	}
	return hex.EncodeToString(raw), nil
}

func (r *Runner) authorizer(request RehearsalRequest) Authorizer {
	if r.Authorizer != nil {
		return r.Authorizer
	}
	return PermissionSet(request.Permissions)
}

// Rehearse runs all safe stages inside a generated temporary namespace. The
// returned report is data-only and can never contain secret material.
func (r *Runner) Rehearse(ctx context.Context, request RehearsalRequest) (report RehearsalReport) {
	started := r.now()
	report = RehearsalReport{
		Mode:                       "rehearsal",
		Status:                     StatusPassed,
		Steps:                      []StepResult{},
		MissingPermissions:         []MissingPermission{},
		Failures:                   []Failure{},
		ProductionSecretsUnchanged: true,
		ProductionAuditUnchanged:   true,
		StartedAt:                  started,
	}
	defer func() {
		report.FinishedAt = r.now()
	}()

	if r.Store == nil {
		r.fail(&report, StepPrepare, "runner.store", StepPrepare, "", "", "secret store is not configured")
		r.fillSkipped(&report, "secret store is not configured")
		return report
	}
	if failures := validateConfig(request.Config); len(failures) > 0 {
		for _, failure := range failures {
			r.recordFailure(&report, failure)
		}
		report.Steps = append(report.Steps, StepResult{
			Step:     StepPrepare,
			Status:   StatusFailed,
			Location: report.FailureLocation,
			Message:  "service configuration is invalid",
		})
		r.fillSkipped(&report, "service configuration is invalid")
		return report
	}

	id, err := r.newID()
	if err != nil {
		r.fail(&report, StepPrepare, "runner.rehearsal_id", StepPrepare, "", "", err.Error())
		r.fillSkipped(&report, "rehearsal id could not be generated")
		return report
	}
	report.RehearsalID = id
	report.SourceNamespace = request.Config.Namespace
	report.TemporaryNamespace = temporaryNamespace(request.Config.ServiceID, id)
	if report.TemporaryNamespace == request.Config.Namespace {
		r.fail(&report, StepPrepare, "runner.temporary_namespace", StepPrepare, "", "", "temporary namespace equals production namespace")
		r.fillSkipped(&report, "temporary namespace is unsafe")
		return report
	}

	store := guardStore(r.Store, request.Config.Namespace)
	ref := SecretRef{Namespace: report.TemporaryNamespace, Name: request.Config.SecretName}
	authorizer := r.authorizer(request)
	allowed := r.preflightPermissions(ctx, &report, authorizer, ref)

	if !r.prepare(ctx, &report, store, request.Config, ref) {
		r.fillSkipped(&report, "temporary namespace could not be prepared")
		return report
	}

	baseline, readOK := r.read(ctx, &report, store, ref, allowed[StepRead])
	writeOK := r.write(ctx, &report, store, ref, allowed[StepWrite])
	deriveOK := r.derive(ctx, &report, store, ref, allowed[StepDerive], writeOK)
	r.rollback(ctx, &report, store, ref, allowed[StepRollback], baseline, readOK, deriveOK)
	r.cleanup(ctx, &report, store, report.TemporaryNamespace)
	r.finish(&report)
	return report
}

func validateConfig(config ServiceConfig) []Failure {
	var failures []Failure
	add := func(field, message string) {
		failures = append(failures, Failure{
			Step:     StepPrepare,
			Location: "config." + field,
			Resource: "service-config",
			Message:  message,
		})
	}
	if strings.TrimSpace(config.ServiceID) == "" {
		add("service_id", "service_id is required")
	}
	if strings.TrimSpace(config.Namespace) == "" {
		add("namespace", "namespace is required")
	}
	if strings.TrimSpace(config.ConfigName) == "" {
		add("config_name", "config_name is required")
	}
	if strings.TrimSpace(config.SecretName) == "" {
		add("secret_name", "secret_name is required")
	}
	if strings.TrimSpace(config.KeyName) == "" {
		add("key_name", "key_name is required")
	}
	if config.Version < 1 {
		add("version", "version must be at least 1")
	}
	return failures
}

func temporaryNamespace(serviceID, id string) string {
	return "rehearsal-" + namespaceToken(serviceID) + "-" + id
}

func namespaceToken(value string) string {
	var builder strings.Builder
	for _, r := range strings.ToLower(value) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			builder.WriteRune(r)
		default:
			builder.WriteByte('-')
		}
		if builder.Len() >= 24 {
			break
		}
	}
	token := strings.Trim(builder.String(), "-")
	if token == "" {
		return "service"
	}
	return token
}

func (r *Runner) preflightPermissions(ctx context.Context, report *RehearsalReport, authorizer Authorizer, ref SecretRef) map[Step]bool {
	allowed := make(map[Step]bool, len(requiredPermissions))
	for _, requirement := range requiredPermissions {
		ok := authorizer.Can(ctx, ref.Namespace, requirement.permission)
		allowed[requirement.step] = ok
		if ok {
			continue
		}
		missing := MissingPermission{
			Step:       requirement.step,
			Permission: requirement.permission,
			Resource:   ref.String(),
		}
		report.MissingPermissions = append(report.MissingPermissions, missing)
	}
	return allowed
}

func (r *Runner) fail(report *RehearsalReport, step Step, location string, resultStep Step, permission, resource, message string) {
	r.recordFailure(report, Failure{
		Step:       step,
		Location:   location,
		Resource:   resource,
		Permission: permission,
		Message:    message,
	})
	report.Steps = append(report.Steps, StepResult{
		Step:       resultStep,
		Status:     StatusFailed,
		Permission: permission,
		Location:   location,
		Message:    message,
	})
}

func (r *Runner) recordFailure(report *RehearsalReport, failure Failure) {
	report.Status = StatusFailed
	report.Failures = append(report.Failures, failure)
	if report.FailedStep == "" {
		report.FailedStep = failure.Step
		report.FailureLocation = failure.Location
	}
}

func (r *Runner) finish(report *RehearsalReport) {
	if len(report.Failures) > 0 {
		report.Status = StatusFailed
	}
}

func (r *Runner) fillSkipped(report *RehearsalReport, message string) {
	for _, requirement := range requiredPermissions {
		if hasStep(report.Steps, requirement.step) {
			continue
		}
		report.Steps = append(report.Steps, StepResult{
			Step:       requirement.step,
			Status:     StatusSkipped,
			Permission: requirement.permission,
			Message:    message,
		})
	}
	r.finish(report)
}

func hasStep(steps []StepResult, step Step) bool {
	for _, result := range steps {
		if result.Step == step {
			return true
		}
	}
	return false
}
