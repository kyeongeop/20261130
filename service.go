package rotation

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

type Service struct {
	mu    sync.Mutex
	store Store
	now   func() time.Time
}

type ServiceOption func(*Service)

func WithClock(clock func() time.Time) ServiceOption {
	return func(service *Service) {
		if clock != nil {
			service.now = clock
		}
	}
}

func NewService(store Store, options ...ServiceOption) *Service {
	service := &Service{
		store: store,
		now:   time.Now,
	}
	for _, option := range options {
		option(service)
	}
	return service
}

func (s *Service) CreateEnvironment(ctx context.Context, id, name string) (Environment, error) {
	id = strings.TrimSpace(id)
	name = strings.TrimSpace(name)
	if id == "" || name == "" {
		return Environment{}, fmt.Errorf("%w: environment id and name are required", ErrInvalidInput)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, err := s.store.GetEnvironment(ctx, id); err == nil {
		return Environment{}, fmt.Errorf("%w: environment %q already exists", ErrInvalidInput, id)
	} else if !errors.Is(err, ErrNotFound) {
		return Environment{}, err
	}
	now := s.now().UTC()
	environment := Environment{
		ID:         id,
		Name:       name,
		SyncStatus: SyncStatusNeverSynced,
		UpdatedAt:  now,
	}
	if err := s.store.SaveEnvironment(ctx, environment); err != nil {
		return Environment{}, fmt.Errorf("save environment: %w", err)
	}
	return environment, nil
}

// InstallPlan activates a plan in exactly one environment. Environments that
// previously synchronized from this source are marked as out of sync but keep
// their current plan until a propagation succeeds.
func (s *Service) InstallPlan(ctx context.Context, environmentID string, plan Plan) (Environment, error) {
	environmentID = strings.TrimSpace(environmentID)
	if environmentID == "" || plan.ID == "" || plan.Version <= 0 || plan.Name == "" {
		return Environment{}, fmt.Errorf("%w: environment, plan id, version, and name are required", ErrInvalidInput)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	environment, err := s.store.GetEnvironment(ctx, environmentID)
	if err != nil {
		return Environment{}, err
	}
	plan = clonePlan(plan)
	now := s.now().UTC()
	if plan.CreatedAt.IsZero() {
		plan.CreatedAt = now
	}
	if plan.LineageID == "" {
		plan.LineageID = plan.ID
	}
	if err := s.store.SavePlan(ctx, plan); err != nil {
		return Environment{}, fmt.Errorf("save plan: %w", err)
	}

	environment.CurrentPlanID = plan.ID
	environment.CurrentPlanVersion = plan.Version
	environment.SyncStatus = SyncStatusSynchronized
	environment.OutOfSyncSince = nil
	environment.UpdatedAt = now
	environment.appendCurrentPoint(now)
	if err := s.store.SaveEnvironment(ctx, environment); err != nil {
		return Environment{}, fmt.Errorf("save environment: %w", err)
	}
	s.audit(ctx, environment.ID, EventPlanActivated,
		fmt.Sprintf("plan %s v%d activated", plan.ID, plan.Version), now)

	if err := s.markDownstreamOutOfSync(ctx, environment, now); err != nil {
		return Environment{}, err
	}
	return environment, nil
}

func (s *Service) RotateKey(ctx context.Context, environmentID string) (KeyVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	environment, err := s.store.GetEnvironment(ctx, environmentID)
	if err != nil {
		return KeyVersion{}, err
	}
	if environment.CurrentPlanID == "" {
		return KeyVersion{}, fmt.Errorf("%w: activate a plan before rotating its key", ErrInvalidInput)
	}

	now := s.now().UTC()
	keys, err := s.store.ListKeyVersions(ctx, environmentID)
	if err != nil {
		return KeyVersion{}, fmt.Errorf("list key versions: %w", err)
	}
	var version int64 = 1
	if len(keys) > 0 {
		version = keys[len(keys)-1].Version + 1
	}
	for index := range keys {
		if keys[index].Status != KeyStatusActive {
			continue
		}
		keys[index].Status = KeyStatusRetired
		keys[index].RetiredAt = timePointer(now)
		if err := s.store.SaveKeyVersion(ctx, keys[index]); err != nil {
			return KeyVersion{}, fmt.Errorf("retire key version: %w", err)
		}
	}

	material := make([]byte, 32)
	if _, err := rand.Read(material); err != nil {
		return KeyVersion{}, fmt.Errorf("generate key material: %w", err)
	}
	fingerprint := sha256.Sum256(material)
	key := KeyVersion{
		ID:          newID("key"),
		Environment: environmentID,
		PlanID:      environment.CurrentPlanID,
		Version:     version,
		Fingerprint: hex.EncodeToString(fingerprint[:]),
		Status:      KeyStatusActive,
		CreatedAt:   now,
	}
	if err := s.store.SaveKeyVersion(ctx, key); err != nil {
		return KeyVersion{}, fmt.Errorf("save key version: %w", err)
	}

	environment.CurrentKeyID = key.ID
	environment.CurrentKeyVersion = key.Version
	environment.UpdatedAt = now
	environment.appendCurrentPoint(now)
	if err := s.store.SaveEnvironment(ctx, environment); err != nil {
		return KeyVersion{}, fmt.Errorf("save environment: %w", err)
	}
	s.audit(ctx, environmentID, EventKeyRotated,
		fmt.Sprintf("key v%d activated for plan %s", key.Version, environment.CurrentPlanID), now)
	return key, nil
}

func (s *Service) markDownstreamOutOfSync(ctx context.Context, source Environment, now time.Time) error {
	environments, err := s.store.ListEnvironments(ctx)
	if err != nil {
		return fmt.Errorf("list environments: %w", err)
	}
	for _, candidate := range environments {
		if candidate.ID == source.ID || candidate.SyncSource != source.ID {
			continue
		}
		if candidate.CurrentPlanID == source.CurrentPlanID &&
			candidate.CurrentPlanVersion == source.CurrentPlanVersion {
			continue
		}
		candidate.SyncStatus = SyncStatusOutOfSync
		if candidate.OutOfSyncSince == nil {
			candidate.OutOfSyncSince = timePointer(now)
		}
		candidate.UpdatedAt = now
		if err := s.store.SaveEnvironment(ctx, candidate); err != nil {
			return fmt.Errorf("mark environment %s out of sync: %w", candidate.ID, err)
		}
		s.audit(ctx, candidate.ID, EventSyncInterrupted,
			fmt.Sprintf("new plan %s v%d is waiting for propagation from %s",
				source.CurrentPlanID, source.CurrentPlanVersion, source.ID), now)
	}
	return nil
}

func timePointer(value time.Time) *time.Time {
	return &value
}

func newID(prefix string) string {
	bytes := make([]byte, 8)
	if _, err := rand.Read(bytes); err != nil {
		return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	}
	return prefix + "-" + hex.EncodeToString(bytes)
}

func (s *Service) audit(ctx context.Context, environment, eventType, message string, at time.Time) {
	_ = s.store.AppendEvent(ctx, AuditEvent{
		ID:          newID("event"),
		At:          at,
		Environment: environment,
		Type:        eventType,
		Message:     message,
	})
}
