package console

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type Service struct {
	Store        *Store
	Now          func() time.Time
	PendingTTL   time.Duration
	ExecutionTTL time.Duration
}

func NewService(store *Store) *Service {
	return &Service{
		Store:        store,
		Now:          store.Now,
		PendingTTL:   approvalPendingTTL,
		ExecutionTTL: approvalExecutionTTL,
	}
}

const approvalSelect = `
	SELECT a.id, a.action, a.target_type, a.target_id, a.payload, a.reason,
		a.status, a.requested_by, ru.username, a.requested_at, a.expires_at,
		a.approved_by, au.username, a.approved_at, a.approval_expires_at,
		a.executed_by, eu.username, a.executed_at, a.decision_note
	FROM approvals a
	JOIN users ru ON ru.id = a.requested_by
	LEFT JOIN users au ON au.id = a.approved_by
	LEFT JOIN users eu ON eu.id = a.executed_by`

func (s *Service) CreateApproval(ctx context.Context, requester User, input CreateApprovalInput) (Approval, error) {
	if requester.Role != roleAdmin {
		return Approval{}, ErrForbidden
	}
	input.Action = strings.TrimSpace(input.Action)
	input.TargetID = strings.TrimSpace(input.TargetID)
	input.Reason = strings.TrimSpace(input.Reason)
	if len([]rune(input.Reason)) < 5 {
		return Approval{}, invalid("请填写至少 5 个字符的申请原因")
	}
	targetType, payload, err := s.validateAction(ctx, s.Store.DB(), input)
	if err != nil {
		return Approval{}, err
	}
	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		return Approval{}, fmt.Errorf("encode approval payload: %w", err)
	}
	id, err := randomToken(18)
	if err != nil {
		return Approval{}, err
	}
	id = "apr_" + id
	now := s.Now().UTC()
	expires := now.Add(s.PendingTTL)

	tx, err := s.Store.DB().BeginTx(ctx, nil)
	if err != nil {
		return Approval{}, fmt.Errorf("begin approval request: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO approvals(id, action, target_type, target_id, payload, reason,
			status, requested_by, requested_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, 'pending', ?, ?, ?)`,
		id, input.Action, targetType, input.TargetID, string(payloadJSON),
		input.Reason, requester.ID, unixTime(now), unixTime(expires)); err != nil {
		return Approval{}, fmt.Errorf("create approval: %w", err)
	}
	if err := s.Store.appendAudit(ctx, tx, requester, "approval.request", "approval", id,
		"pending", map[string]any{
			"action": input.Action, "target_id": input.TargetID, "payload": payload,
		}, true); err != nil {
		return Approval{}, err
	}
	if err := tx.Commit(); err != nil {
		return Approval{}, fmt.Errorf("commit approval request: %w", err)
	}
	return s.GetApproval(ctx, requester, id)
}

func (s *Service) validateAction(ctx context.Context, q queryer, input CreateApprovalInput) (string, map[string]any, error) {
	switch input.Action {
	case ActionDestroyKey:
		if input.TargetID == "" {
			return "", nil, invalid("销毁密钥时必须指定密钥")
		}
		key, err := getKeyQuery(ctx, q, input.TargetID)
		if err != nil {
			return "", nil, err
		}
		if key.Status != "active" {
			return "", nil, stateError(ErrConflict, "该密钥已销毁")
		}
		return "key", map[string]any{}, nil
	case ActionShortenRotation:
		if input.TargetID == "" {
			return "", nil, invalid("缩短轮换窗口时必须指定密钥")
		}
		key, err := getKeyQuery(ctx, q, input.TargetID)
		if err != nil {
			return "", nil, err
		}
		if key.Status != "active" {
			return "", nil, stateError(ErrConflict, "已销毁的密钥不能调整轮换窗口")
		}
		days, err := payloadInt(input.Payload, "window_days")
		if err != nil {
			return "", nil, err
		}
		if days <= 0 {
			return "", nil, invalid("轮换窗口必须大于 0 天")
		}
		if days >= key.RotationWindowDays {
			return "", nil, invalid("新窗口必须小于当前 %d 天；延长窗口不属于高风险动作", key.RotationWindowDays)
		}
		return "key", map[string]any{"window_days": days}, nil
	case ActionDisableAudit:
		if input.TargetID != "" {
			return "", nil, invalid("关闭审计是全局动作，不能指定密钥")
		}
		enabled, err := s.Store.auditEnabled(ctx, q)
		if err != nil {
			return "", nil, err
		}
		if !enabled {
			return "", nil, stateError(ErrConflict, "审计已处于关闭状态")
		}
		return "global", map[string]any{}, nil
	default:
		return "", nil, invalid("不支持的高风险动作: %s", input.Action)
	}
}

func payloadInt(payload map[string]any, name string) (int, error) {
	if payload == nil {
		return 0, invalid("缺少 %s", name)
	}
	switch value := payload[name].(type) {
	case float64:
		if value != float64(int(value)) {
			return 0, invalid("%s 必须是整数", name)
		}
		return int(value), nil
	case int:
		return value, nil
	case json.Number:
		n, err := strconv.Atoi(value.String())
		if err != nil {
			return 0, invalid("%s 必须是整数", name)
		}
		return n, nil
	default:
		return 0, invalid("缺少有效的 %s", name)
	}
}

func getKeyQuery(ctx context.Context, q queryer, id string) (Key, error) {
	row := q.QueryRowContext(ctx, `
		SELECT id, name, environment, fingerprint, status, rotation_window_days,
			created_at, rotated_at, destroyed_at
		FROM keys WHERE id = ?`, id)
	key, err := scanKey(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Key{}, stateError(ErrNotFound, "密钥不存在")
		}
		return Key{}, err
	}
	return key, nil
}

func (s *Service) GetApproval(ctx context.Context, actor User, id string) (Approval, error) {
	if err := s.expireStale(ctx); err != nil {
		return Approval{}, err
	}
	row := s.Store.DB().QueryRowContext(ctx, approvalSelect+` WHERE a.id = ?`, id)
	approval, err := scanApproval(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Approval{}, ErrNotFound
		}
		return Approval{}, err
	}
	s.decorate(&approval, actor)
	return approval, nil
}

func (s *Service) ListApprovals(ctx context.Context, actor User) ([]Approval, error) {
	if err := s.expireStale(ctx); err != nil {
		return nil, err
	}
	rows, err := s.Store.DB().QueryContext(ctx, approvalSelect+`
		ORDER BY
			CASE a.status
				WHEN 'pending' THEN 0 WHEN 'approved' THEN 1
				WHEN 'executed' THEN 2 ELSE 3
			END,
			a.requested_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("list approvals: %w", err)
	}
	defer rows.Close()
	var approvals []Approval
	for rows.Next() {
		approval, err := scanApproval(rows)
		if err != nil {
			return nil, err
		}
		s.decorate(&approval, actor)
		approvals = append(approvals, approval)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate approvals: %w", err)
	}
	if approvals == nil {
		approvals = []Approval{}
	}
	return approvals, nil
}

func scanApproval(row rowScanner) (Approval, error) {
	var a Approval
	var payload string
	var requestedAt, expiresAt int64
	var approvedBy, executedBy sql.NullInt64
	var approvedByName, executedByName sql.NullString
	var approvedAt, approvalExpiresAt, executedAt sql.NullInt64
	err := row.Scan(&a.ID, &a.Action, &a.TargetType, &a.TargetID, &payload,
		&a.Reason, &a.Status, &a.RequestedBy.ID, &a.RequestedBy.Username,
		&requestedAt, &expiresAt, &approvedBy, &approvedByName, &approvedAt,
		&approvalExpiresAt, &executedBy, &executedByName, &executedAt,
		&a.DecisionNote)
	if err != nil {
		return Approval{}, err
	}
	a.Payload = payload
	a.RequestedAt = fromUnix(requestedAt)
	a.ExpiresAt = fromUnix(expiresAt)
	a.EffectiveExpiresAt = a.ExpiresAt
	if err := json.Unmarshal([]byte(payload), &a.PayloadValue); err != nil {
		a.PayloadValue = map[string]any{}
	}
	if approvedBy.Valid {
		a.ApprovedBy = &UserRef{ID: approvedBy.Int64, Username: approvedByName.String}
	}
	a.ApprovedAt = nullTime(approvedAt)
	a.ApprovalExpiresAt = nullTime(approvalExpiresAt)
	if a.ApprovalExpiresAt != nil {
		a.EffectiveExpiresAt = *a.ApprovalExpiresAt
	}
	if executedBy.Valid {
		a.ExecutedBy = &UserRef{ID: executedBy.Int64, Username: executedByName.String}
	}
	a.ExecutedAt = nullTime(executedAt)
	return a, nil
}

func (s *Service) decorate(a *Approval, actor User) {
	now := s.Now().UTC()
	if a.Status == statusPending && a.RequestedBy.ID != actor.ID && now.Before(a.ExpiresAt) {
		a.CanApprove = true
	}
	if a.Status == statusApproved && a.RequestedBy.ID == actor.ID &&
		a.ApprovalExpiresAt != nil && now.Before(*a.ApprovalExpiresAt) {
		a.CanExecute = true
	}
}
