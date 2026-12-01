package rotation

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"
)

// MemoryStore is intended for tests and local evaluation. It needs no external
// database and provides the same contract as the SQL-backed store.
type MemoryStore struct {
	mu           sync.RWMutex
	environments map[string]Environment
	plans        map[string]Plan
	keys         map[string]KeyVersion
	events       []AuditEvent
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		environments: make(map[string]Environment),
		plans:        make(map[string]Plan),
		keys:         make(map[string]KeyVersion),
	}
}

func (s *MemoryStore) SaveEnvironment(_ context.Context, environment Environment) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.environments[environment.ID] = cloneEnvironment(environment)
	return nil
}

func (s *MemoryStore) GetEnvironment(_ context.Context, id string) (Environment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	environment, ok := s.environments[id]
	if !ok {
		return Environment{}, fmt.Errorf("%w: environment %q", ErrNotFound, id)
	}
	return cloneEnvironment(environment), nil
}

func (s *MemoryStore) ListEnvironments(_ context.Context) ([]Environment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]Environment, 0, len(s.environments))
	for _, environment := range s.environments {
		result = append(result, cloneEnvironment(environment))
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result, nil
}

func (s *MemoryStore) SavePlan(_ context.Context, plan Plan) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.plans[plan.ID] = clonePlan(plan)
	return nil
}

func (s *MemoryStore) GetPlan(_ context.Context, id string) (Plan, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	plan, ok := s.plans[id]
	if !ok {
		return Plan{}, fmt.Errorf("%w: plan %q", ErrNotFound, id)
	}
	return clonePlan(plan), nil
}

func (s *MemoryStore) SaveKeyVersion(_ context.Context, key KeyVersion) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys[key.ID] = key
	return nil
}

func (s *MemoryStore) GetKeyVersion(_ context.Context, id string) (KeyVersion, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	key, ok := s.keys[id]
	if !ok {
		return KeyVersion{}, fmt.Errorf("%w: key version %q", ErrNotFound, id)
	}
	return key, nil
}

func (s *MemoryStore) ListKeyVersions(_ context.Context, environment string) ([]KeyVersion, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := make([]KeyVersion, 0)
	for _, key := range s.keys {
		if key.Environment == environment {
			result = append(result, key)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Version < result[j].Version })
	return result, nil
}

func (s *MemoryStore) AppendEvent(_ context.Context, event AuditEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, event)
	return nil
}

func (s *MemoryStore) ListEvents(_ context.Context, limit int) ([]AuditEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 || limit > len(s.events) {
		limit = len(s.events)
	}
	result := make([]AuditEvent, 0, limit)
	for i := len(s.events) - limit; i < len(s.events); i++ {
		result = append(result, s.events[i])
	}
	return result, nil
}

func cloneEnvironment(environment Environment) Environment {
	environment.History = append([]VersionPoint(nil), environment.History...)
	environment.LastSyncAt = cloneTime(environment.LastSyncAt)
	environment.OutOfSyncSince = cloneTime(environment.OutOfSyncSince)
	return environment
}

func clonePlan(plan Plan) Plan {
	plan.Steps = append([]PlanStep(nil), plan.Steps...)
	if plan.Metadata != nil {
		plan.Metadata = make(map[string]string, len(plan.Metadata))
		for key, value := range plan.Metadata {
			plan.Metadata[key] = value
		}
	}
	return plan
}

func cloneTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}
