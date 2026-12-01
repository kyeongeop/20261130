package console

import (
	"errors"
	"fmt"
	"time"
)

const (
	ActionDestroyKey       = "key.destroy"
	ActionShortenRotation  = "rotation.shorten"
	ActionDisableAudit     = "audit.disable"
	ActionEnableAudit      = "audit.enable"
	ActionRotateKey        = "key.rotate"
	statusPending          = "pending"
	statusApproved         = "approved"
	statusRejected         = "rejected"
	statusExecuted         = "executed"
	statusExpired          = "expired"
	statusCancelled        = "cancelled"
	roleAdmin              = "admin"
	auditDisabledSetting   = "audit_enabled"
	approvalPendingTTL     = 30 * time.Minute
	approvalExecutionTTL   = 10 * time.Minute
	defaultRotationDays    = 90
	sessionTTL             = 8 * time.Hour
	passwordHashIterations = 310000
)

var (
	ErrNotFound  = errors.New("not found")
	ErrForbidden = errors.New("forbidden")
	ErrConflict  = errors.New("conflict")
	ErrExpired   = errors.New("expired")
	ErrInvalid   = errors.New("invalid request")
)

// ValidationError carries a safe, user-facing explanation.
type ValidationError struct {
	Message string
}

func (e *ValidationError) Error() string { return e.Message }
func (e *ValidationError) Unwrap() error { return ErrInvalid }

type StateError struct {
	Kind    error
	Message string
}

func (e *StateError) Error() string { return e.Message }
func (e *StateError) Unwrap() error { return e.Kind }

func invalid(format string, args ...any) error {
	return &ValidationError{Message: fmt.Sprintf(format, args...)}
}

func stateError(kind error, format string, args ...any) error {
	return &StateError{Kind: kind, Message: fmt.Sprintf(format, args...)}
}

type User struct {
	ID           int64  `json:"id"`
	Username     string `json:"username"`
	Role         string `json:"role"`
	PasswordHash string `json:"-"`
}

type Session struct {
	User      User
	CSRFToken string
	ExpiresAt time.Time
}

type Key struct {
	ID                 string     `json:"id"`
	Name               string     `json:"name"`
	Environment        string     `json:"environment"`
	Fingerprint        string     `json:"fingerprint"`
	Status             string     `json:"status"`
	RotationWindowDays int        `json:"rotation_window_days"`
	CreatedAt          time.Time  `json:"created_at"`
	RotatedAt          time.Time  `json:"rotated_at"`
	DestroyedAt        *time.Time `json:"destroyed_at,omitempty"`
}

type Approval struct {
	ID                 string     `json:"id"`
	Action             string     `json:"action"`
	TargetType         string     `json:"target_type"`
	TargetID           string     `json:"target_id"`
	Payload            string     `json:"-"`
	PayloadValue       any        `json:"payload"`
	Reason             string     `json:"reason"`
	Status             string     `json:"status"`
	RequestedBy        UserRef    `json:"requested_by"`
	RequestedAt        time.Time  `json:"requested_at"`
	ExpiresAt          time.Time  `json:"expires_at"`
	ApprovedBy         *UserRef   `json:"approved_by,omitempty"`
	ApprovedAt         *time.Time `json:"approved_at,omitempty"`
	ApprovalExpiresAt  *time.Time `json:"approval_expires_at,omitempty"`
	ExecutedBy         *UserRef   `json:"executed_by,omitempty"`
	ExecutedAt         *time.Time `json:"executed_at,omitempty"`
	DecisionNote       string     `json:"decision_note,omitempty"`
	CanApprove         bool       `json:"can_approve"`
	CanExecute         bool       `json:"can_execute"`
	EffectiveExpiresAt time.Time  `json:"effective_expires_at"`
}

type UserRef struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

type AuditEvent struct {
	ID         int64          `json:"id"`
	OccurredAt time.Time      `json:"occurred_at"`
	Actor      UserRef        `json:"actor"`
	Action     string         `json:"action"`
	ObjectType string         `json:"object_type"`
	ObjectID   string         `json:"object_id"`
	Outcome    string         `json:"outcome"`
	Detail     map[string]any `json:"detail"`
	PrevHash   string         `json:"prev_hash"`
	Hash       string         `json:"hash"`
}

type AuditResult struct {
	Events    []AuditEvent `json:"events"`
	Integrity string       `json:"integrity"`
}

type CreateApprovalInput struct {
	Action   string         `json:"action"`
	TargetID string         `json:"target_id"`
	Payload  map[string]any `json:"payload"`
	Reason   string         `json:"reason"`
}

type ApprovalResult struct {
	Approval Approval `json:"approval"`
	Message  string   `json:"message,omitempty"`
}

type LoginResult struct {
	User      User   `json:"user"`
	CSRFToken string `json:"csrf_token"`
}
