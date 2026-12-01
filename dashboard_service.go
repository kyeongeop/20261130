package rotation

import (
	"context"
	"fmt"
	"time"
)

func (s *Service) Dashboard(ctx context.Context) (Dashboard, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now().UTC()
	environments, err := s.store.ListEnvironments(ctx)
	if err != nil {
		return Dashboard{}, fmt.Errorf("list environments: %w", err)
	}
	plans := make(map[string]Plan, len(environments))
	latestVersions := make(map[string]int64)
	for _, environment := range environments {
		if environment.CurrentPlanID == "" {
			continue
		}
		plan, lookupErr := s.store.GetPlan(ctx, environment.CurrentPlanID)
		if lookupErr != nil {
			continue
		}
		plans[environment.CurrentPlanID] = plan
		if plan.Version > latestVersions[plan.LineageID] {
			latestVersions[plan.LineageID] = plan.Version
		}
	}

	events, err := s.store.ListEvents(ctx, 20)
	if err != nil {
		return Dashboard{}, fmt.Errorf("list audit events: %w", err)
	}
	dashboard := Dashboard{
		GeneratedAt:           now,
		Environments:          make([]EnvironmentStatus, 0, len(environments)),
		OutOfSyncEnvironments: make([]string, 0),
		RecentEvents:          events,
	}
	for _, environment := range environments {
		status, err := s.environmentStatus(ctx, environment, plans, latestVersions, now)
		if err != nil {
			return Dashboard{}, err
		}
		if status.SyncStatus == SyncStatusOutOfSync {
			dashboard.OutOfSyncEnvironments = append(dashboard.OutOfSyncEnvironments, environment.ID)
		}
		dashboard.Environments = append(dashboard.Environments, status)
	}
	return dashboard, nil
}

func (s *Service) environmentStatus(
	ctx context.Context,
	environment Environment,
	plans map[string]Plan,
	latestVersions map[string]int64,
	now time.Time,
) (EnvironmentStatus, error) {
	status := EnvironmentStatus{
		ID:         environment.ID,
		Name:       environment.Name,
		Paused:     environment.Paused,
		SyncStatus: environment.SyncStatus,
		SyncSource: environment.SyncSource,
		LastSyncAt: cloneTime(environment.LastSyncAt),
		UpdatedAt:  environment.UpdatedAt,
	}
	if plan, ok := plans[environment.CurrentPlanID]; ok {
		summary := planSummary(plan)
		status.Plan = summary
		if latest := latestVersions[plan.LineageID]; latest > plan.Version {
			status.PlanVersionLag = latest - plan.Version
		}
	}
	if environment.CurrentKeyID != "" {
		key, err := s.store.GetKeyVersion(ctx, environment.CurrentKeyID)
		if err == nil {
			status.Key = keySummary(key)
		}
	}

	since := cloneTime(environment.OutOfSyncSince)
	if status.SyncStatus == SyncStatusSynchronized {
		if drift := s.detectSourceDrift(ctx, environment); drift != nil {
			status.SyncStatus = SyncStatusOutOfSync
			since = drift
		}
	}
	if status.SyncStatus == SyncStatusOutOfSync {
		if since == nil {
			since = timePointer(environment.UpdatedAt)
		}
		status.OutOfSyncSince = since
		seconds := int64(now.Sub(*since).Seconds())
		if seconds < 0 {
			seconds = 0
		}
		status.OutOfSyncForSeconds = &seconds
	}
	return status, nil
}

func (s *Service) detectSourceDrift(ctx context.Context, environment Environment) *time.Time {
	if environment.SyncSource == "" || environment.CurrentPlanID == "" {
		return nil
	}
	source, err := s.store.GetEnvironment(ctx, environment.SyncSource)
	if err != nil {
		return nil
	}
	sourcePlan, sourceErr := s.store.GetPlan(ctx, source.CurrentPlanID)
	currentPlan, currentErr := s.store.GetPlan(ctx, environment.CurrentPlanID)
	if sourceErr != nil || currentErr != nil {
		return nil
	}
	if sourcePlan.LineageID == currentPlan.LineageID &&
		sourcePlan.Version == currentPlan.Version {
		return nil
	}
	if source.UpdatedAt.IsZero() {
		return timePointer(environment.UpdatedAt)
	}
	return timePointer(source.UpdatedAt)
}

func planSummary(plan Plan) PlanSummary {
	return PlanSummary{
		ID:        plan.ID,
		LineageID: plan.LineageID,
		Version:   plan.Version,
		Name:      plan.Name,
		CreatedAt: timePointer(plan.CreatedAt),
	}
}

func keySummary(key KeyVersion) KeySummary {
	return KeySummary{
		ID:          key.ID,
		Version:     key.Version,
		Fingerprint: key.Fingerprint,
		CreatedAt:   timePointer(key.CreatedAt),
		Status:      key.Status,
	}
}
