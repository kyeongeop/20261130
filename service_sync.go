package rotation

import (
	"context"
	"fmt"
	"strings"
	"time"
)

func (s *Service) CopyPlan(ctx context.Context, request CopyPlanRequest) (CopyPlanResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sourceID := strings.TrimSpace(request.SourceEnvironment)
	targetID := strings.TrimSpace(request.TargetEnvironment)
	if sourceID == "" || targetID == "" || sourceID == targetID {
		return CopyPlanResult{}, fmt.Errorf("%w: source and target must be different environments", ErrInvalidInput)
	}

	source, err := s.store.GetEnvironment(ctx, sourceID)
	if err != nil {
		return CopyPlanResult{}, err
	}
	sourcePlan, err := s.store.GetPlan(ctx, source.CurrentPlanID)
	if err != nil {
		return CopyPlanResult{}, fmt.Errorf("load source plan: %w", err)
	}
	target, err := s.store.GetEnvironment(ctx, targetID)
	if err != nil {
		return CopyPlanResult{}, err
	}
	if target.Paused {
		now := s.now().UTC()
		target = s.markOutOfSync(ctx, target, now)
		s.audit(ctx, targetID, EventSyncInterrupted,
			fmt.Sprintf("copy of plan %s v%d interrupted: environment is paused",
				sourcePlan.ID, sourcePlan.Version), now)
		return CopyPlanResult{}, fmt.Errorf("%w: %s", ErrEnvironmentPaused, targetID)
	}

	now := s.now().UTC()
	copiedPlan, err := s.installCopiedPlan(ctx, target, sourcePlan, source.ID, now)
	if err != nil {
		return CopyPlanResult{}, err
	}
	keyCopied := false
	s.audit(ctx, targetID, EventPlanCopied,
		fmt.Sprintf("copied plan %s v%d from %s; key version %d was not copied",
			sourcePlan.ID, sourcePlan.Version, sourceID, target.CurrentKeyVersion), now)
	_ = s.markDownstreamOutOfSync(ctx, target, now)
	return CopyPlanResult{
		SourcePlanID: sourcePlan.ID,
		TargetPlanID: copiedPlan.ID,
		PlanVersion:  copiedPlan.Version,
		KeyCopied:    keyCopied,
	}, nil
}

func (s *Service) SyncMany(ctx context.Context, request SyncRequest) (MultiEnvironmentSyncResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	startedAt := s.now().UTC()
	sourceID := strings.TrimSpace(request.SourceEnvironment)
	if sourceID == "" || len(request.TargetEnvironments) == 0 {
		return MultiEnvironmentSyncResult{}, fmt.Errorf("%w: source and at least one target are required", ErrInvalidInput)
	}
	source, err := s.store.GetEnvironment(ctx, sourceID)
	if err != nil {
		return MultiEnvironmentSyncResult{}, err
	}
	sourcePlan, err := s.store.GetPlan(ctx, source.CurrentPlanID)
	if err != nil {
		return MultiEnvironmentSyncResult{}, fmt.Errorf("load source plan: %w", err)
	}

	result := MultiEnvironmentSyncResult{
		SourceEnvironment: sourceID,
		StartedAt:         startedAt,
		Targets:           make([]TargetSyncResult, 0, len(request.TargetEnvironments)),
	}
	for _, rawTarget := range request.TargetEnvironments {
		targetID := strings.TrimSpace(rawTarget)
		if targetID == "" {
			result.Targets = append(result.Targets, TargetSyncResult{
				Error:      "target environment is empty",
				SyncStatus: SyncStatusNeverSynced,
				KeyCopied:  false,
			})
			continue
		}
		targetResult := s.syncTargetLocked(ctx, source, sourcePlan, targetID, s.now().UTC())
		result.Targets = append(result.Targets, targetResult)
	}
	result.CompletedAt = s.now().UTC()
	return result, nil
}

func (s *Service) syncTargetLocked(
	ctx context.Context, source Environment, sourcePlan Plan, targetID string, now time.Time,
) TargetSyncResult {
	result := TargetSyncResult{
		Environment: targetID,
		PlanID:      sourcePlan.ID,
		PlanVersion: sourcePlan.Version,
		KeyCopied:   false,
	}
	if targetID == source.ID {
		result.Error = "source cannot also be a sync target"
		result.SyncStatus = source.SyncStatus
		return result
	}
	target, err := s.store.GetEnvironment(ctx, targetID)
	if err != nil {
		result.Error = err.Error()
		result.SyncStatus = SyncStatusNeverSynced
		return result
	}
	if target.Paused {
		target = s.markOutOfSync(ctx, target, now)
		s.audit(ctx, targetID, EventSyncInterrupted,
			fmt.Sprintf("propagation of plan %s v%d interrupted: environment is paused",
				sourcePlan.ID, sourcePlan.Version), now)
		result.Error = ErrEnvironmentPaused.Error()
		result.SyncStatus = SyncStatusOutOfSync
		result.OutOfSyncSince = cloneTime(target.OutOfSyncSince)
		return result
	}

	copiedPlan, err := s.installCopiedPlan(ctx, target, sourcePlan, source.ID, now)
	if err != nil {
		target = s.markOutOfSync(ctx, target, now)
		result.Error = err.Error()
		result.SyncStatus = SyncStatusOutOfSync
		result.OutOfSyncSince = cloneTime(target.OutOfSyncSince)
		return result
	}
	result.PlanID = copiedPlan.ID
	result.SyncStatus = SyncStatusSynchronized
	s.audit(ctx, targetID, EventSyncSucceeded,
		fmt.Sprintf("plan %s v%d propagated from %s; environment key v%d kept local",
			copiedPlan.ID, copiedPlan.Version, source.ID, target.CurrentKeyVersion), now)
	_ = s.markDownstreamOutOfSync(ctx, target, now)
	return result
}

func (s *Service) installCopiedPlan(
	ctx context.Context, target Environment, sourcePlan Plan, sourceID string, now time.Time,
) (Plan, error) {
	copiedPlan := clonePlan(sourcePlan)
	copiedPlan.ID = newID("plan")
	copiedPlan.CreatedAt = now
	if err := s.store.SavePlan(ctx, copiedPlan); err != nil {
		return Plan{}, fmt.Errorf("save copied plan: %w", err)
	}

	target.CurrentPlanID = copiedPlan.ID
	target.CurrentPlanVersion = copiedPlan.Version
	target.SyncStatus = SyncStatusSynchronized
	target.SyncSource = sourceID
	target.LastSyncAt = timePointer(now)
	target.OutOfSyncSince = nil
	target.UpdatedAt = now
	target.appendCurrentPoint(now)
	if err := s.store.SaveEnvironment(ctx, target); err != nil {
		return Plan{}, fmt.Errorf("save target environment: %w", err)
	}
	return copiedPlan, nil
}

func (s *Service) markOutOfSync(ctx context.Context, environment Environment, now time.Time) Environment {
	environment.SyncStatus = SyncStatusOutOfSync
	if environment.OutOfSyncSince == nil {
		environment.OutOfSyncSince = timePointer(now)
	}
	environment.UpdatedAt = now
	_ = s.store.SaveEnvironment(ctx, environment)
	return environment
}

func (s *Service) Pause(ctx context.Context, environmentID string) (Environment, error) {
	return s.setPaused(ctx, environmentID, true)
}

func (s *Service) Resume(ctx context.Context, environmentID string) (Environment, error) {
	return s.setPaused(ctx, environmentID, false)
}

func (s *Service) setPaused(ctx context.Context, environmentID string, paused bool) (Environment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	environment, err := s.store.GetEnvironment(ctx, environmentID)
	if err != nil {
		return Environment{}, err
	}
	now := s.now().UTC()
	environment.Paused = paused
	environment.UpdatedAt = now
	if err := s.store.SaveEnvironment(ctx, environment); err != nil {
		return Environment{}, fmt.Errorf("save environment: %w", err)
	}
	eventType := EventEnvironmentPaused
	message := "environment paused; other environments remain active"
	if !paused {
		eventType = EventEnvironmentResumed
		message = "environment resumed"
	}
	s.audit(ctx, environmentID, eventType, message, now)
	return environment, nil
}
