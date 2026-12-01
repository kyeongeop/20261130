package rotation

import (
	"context"
	"fmt"
	"time"
)

func (s *Service) Rollback(ctx context.Context, environmentID string) (RollbackResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	environment, err := s.store.GetEnvironment(ctx, environmentID)
	if err != nil {
		return RollbackResult{}, err
	}
	if len(environment.History) < 2 {
		return RollbackResult{}, ErrNoRollbackPoint
	}

	now := s.now().UTC()
	point := environment.History[len(environment.History)-2]
	plan, err := s.store.GetPlan(ctx, point.PlanID)
	if err != nil {
		return RollbackResult{}, fmt.Errorf("load rollback plan: %w", err)
	}
	environment.History = environment.History[:len(environment.History)-1]
	environment.CurrentPlanID = plan.ID
	environment.CurrentPlanVersion = plan.Version
	environment.CurrentKeyID = point.KeyID
	environment.CurrentKeyVersion = point.KeyVersion
	environment.SyncStatus = SyncStatusOutOfSync
	if environment.OutOfSyncSince == nil {
		environment.OutOfSyncSince = timePointer(now)
	}
	environment.UpdatedAt = now

	if err := s.restoreKeyPoint(ctx, environmentID, point, now); err != nil {
		return RollbackResult{}, err
	}
	if err := s.store.SaveEnvironment(ctx, environment); err != nil {
		return RollbackResult{}, fmt.Errorf("save rolled back environment: %w", err)
	}
	s.audit(ctx, environmentID, EventEnvironmentRolled,
		fmt.Sprintf("environment rolled back to plan %s v%d and key v%d",
			plan.ID, plan.Version, point.KeyVersion), now)

	key := KeySummary{Version: point.KeyVersion, ID: point.KeyID}
	if point.KeyID != "" {
		if storedKey, lookupErr := s.store.GetKeyVersion(ctx, point.KeyID); lookupErr == nil {
			key = keySummary(storedKey)
		}
	}
	return RollbackResult{
		Environment:    environmentID,
		Plan:           planSummary(plan),
		Key:            key,
		SyncStatus:     environment.SyncStatus,
		OutOfSyncSince: cloneTime(environment.OutOfSyncSince),
	}, nil
}

func (s *Service) restoreKeyPoint(
	ctx context.Context, environmentID string, point VersionPoint, now time.Time,
) error {
	keys, err := s.store.ListKeyVersions(ctx, environmentID)
	if err != nil {
		return fmt.Errorf("list key versions for rollback: %w", err)
	}
	for _, key := range keys {
		if key.Status == KeyStatusActive && key.ID != point.KeyID {
			key.Status = KeyStatusRetired
			key.RetiredAt = timePointer(now)
			if err := s.store.SaveKeyVersion(ctx, key); err != nil {
				return fmt.Errorf("retire key during rollback: %w", err)
			}
		}
	}
	if point.KeyID == "" {
		return nil
	}
	key, err := s.store.GetKeyVersion(ctx, point.KeyID)
	if err != nil {
		return fmt.Errorf("load rollback key: %w", err)
	}
	key.Status = KeyStatusActive
	key.RetiredAt = nil
	if err := s.store.SaveKeyVersion(ctx, key); err != nil {
		return fmt.Errorf("restore rollback key: %w", err)
	}
	return nil
}
