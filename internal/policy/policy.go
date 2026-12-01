package policy

import (
	"errors"
	"time"
)

const (
	ActionRedact = "redact"
	ActionHash   = "hash"
	ActionMask   = "mask"
)

var (
	ErrTenantNotFound   = errors.New("policy: tenant not found")
	ErrEmptyTenantID    = errors.New("policy: tenant id must not be empty")
	ErrEmptyFieldName   = errors.New("policy: field name must not be empty")
	ErrDuplicateField   = errors.New("policy: duplicate field in tenant policy")
	ErrInvalidAction    = errors.New("policy: unsupported masking action")
	ErrInvalidRetention = errors.New("policy: retention days must be positive")
)

type FieldRule struct {
	Field    string `json:"field"`
	Action   string `json:"action"`
	KeepTail int    `json:"keep_tail,omitempty"`
}

type TenantPolicy struct {
	TenantID      string      `json:"tenant_id"`
	RetentionDays int         `json:"retention_days"`
	Fields        []FieldRule `json:"fields"`
}

type Store struct {
	tenants map[string]TenantPolicy
	order   []string
}

func NewStore(policies []TenantPolicy) (*Store, error) {
	store := &Store{tenants: make(map[string]TenantPolicy)}
	for _, tenant := range policies {
		if err := tenant.validate(); err != nil {
			return nil, err
		}
		if _, exists := store.tenants[tenant.TenantID]; exists {
			return nil, ErrDuplicateField
		}
		store.tenants[tenant.TenantID] = tenant
		store.order = append(store.order, tenant.TenantID)
	}
	return store, nil
}

func (tenant TenantPolicy) validate() error {
	if tenant.TenantID == "" {
		return ErrEmptyTenantID
	}
	if tenant.RetentionDays <= 0 {
		return ErrInvalidRetention
	}
	seen := make(map[string]struct{}, len(tenant.Fields))
	for _, rule := range tenant.Fields {
		if rule.Field == "" {
			return ErrEmptyFieldName
		}
		if _, duplicate := seen[rule.Field]; duplicate {
			return ErrDuplicateField
		}
		seen[rule.Field] = struct{}{}
		switch rule.Action {
		case ActionRedact, ActionHash, ActionMask:
		default:
			return ErrInvalidAction
		}
	}
	return nil
}

func (store *Store) Get(tenantID string) (TenantPolicy, error) {
	tenant, ok := store.tenants[tenantID]
	if !ok {
		return TenantPolicy{}, ErrTenantNotFound
	}
	return tenant, nil
}

func (store *Store) List() []TenantPolicy {
	tenants := make([]TenantPolicy, 0, len(store.order))
	for _, tenantID := range store.order {
		tenants = append(tenants, store.tenants[tenantID])
	}
	return tenants
}

func RetentionCutoff(now time.Time, retentionDays int) time.Time {
	return now.AddDate(0, 0, -retentionDays)
}
