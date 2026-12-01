package console

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

func (s *Service) Approve(ctx context.Context, actor User, id, note string) (Approval, error) {
	if actor.Role != roleAdmin {
		return Approval{}, ErrForbidden
	}
	tx, err := s.Store.DB().BeginTx(ctx, nil)
	if err != nil {
		return Approval{}, fmt.Errorf("begin approval: %w", err)
	}
	defer tx.Rollback()

	approval, err := scanApproval(tx.QueryRowContext(ctx, approvalSelect+` WHERE a.id = ?`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Approval{}, ErrNotFound
		}
		return Approval{}, err
	}
	if approval.Status != statusPending {
		return Approval{}, stateError(ErrConflict, "审批单当前状态为 %s，不能审批", approval.Status)
	}
	now := s.Now().UTC()
	if !now.Before(approval.ExpiresAt) {
		if err := s.expireApprovalTx(ctx, tx, approval, "pending"); err != nil {
			return Approval{}, err
		}
		if err := tx.Commit(); err != nil {
			return Approval{}, fmt.Errorf("commit expired approval: %w", err)
		}
		return Approval{}, stateError(ErrExpired, "审批已过期，请重新发起申请")
	}
	if approval.RequestedBy.ID == actor.ID {
		return Approval{}, stateError(ErrForbidden, "申请人不能审批自己的高风险动作")
	}
	approvalExpires := now.Add(s.ExecutionTTL)
	res, err := tx.ExecContext(ctx, `
		UPDATE approvals
		SET status = 'approved', approved_by = ?, approved_at = ?,
			approval_expires_at = ?, decision_note = ?
		WHERE id = ? AND status = 'pending' AND expires_at > ?`,
		actor.ID, unixTime(now), unixTime(approvalExpires),
		trimNote(note, 500), id, unixTime(now))
	if err != nil {
		return Approval{}, fmt.Errorf("approve request: %w", err)
	}
	if affected, _ := res.RowsAffected(); affected != 1 {
		return Approval{}, stateError(ErrConflict, "审批状态已变化，请刷新后重试")
	}
	if err := s.Store.appendAudit(ctx, tx, actor, "approval.approve", "approval", id,
		"approved", map[string]any{
			"action": approval.Action, "requested_by": approval.RequestedBy.Username,
			"execute_before": approvalExpires,
		}, true); err != nil {
		return Approval{}, err
	}
	if err := tx.Commit(); err != nil {
		return Approval{}, fmt.Errorf("commit approval: %w", err)
	}
	return s.GetApproval(ctx, actor, id)
}

func (s *Service) Reject(ctx context.Context, actor User, id, note string) (Approval, error) {
	if actor.Role != roleAdmin {
		return Approval{}, ErrForbidden
	}
	tx, err := s.Store.DB().BeginTx(ctx, nil)
	if err != nil {
		return Approval{}, fmt.Errorf("begin rejection: %w", err)
	}
	defer tx.Rollback()

	approval, err := scanApproval(tx.QueryRowContext(ctx, approvalSelect+` WHERE a.id = ?`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Approval{}, ErrNotFound
		}
		return Approval{}, err
	}
	if approval.Status != statusPending {
		return Approval{}, stateError(ErrConflict, "审批单当前状态为 %s，不能驳回", approval.Status)
	}
	now := s.Now().UTC()
	if !now.Before(approval.ExpiresAt) {
		if err := s.expireApprovalTx(ctx, tx, approval, "pending"); err != nil {
			return Approval{}, err
		}
		if err := tx.Commit(); err != nil {
			return Approval{}, fmt.Errorf("commit expired rejection: %w", err)
		}
		return Approval{}, stateError(ErrExpired, "审批已过期，请重新发起申请")
	}
	if approval.RequestedBy.ID == actor.ID {
		return Approval{}, stateError(ErrForbidden, "申请人不能驳回自己的审批单")
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE approvals SET status = 'rejected', approved_by = ?, approved_at = ?,
			decision_note = ? WHERE id = ? AND status = 'pending'`,
		actor.ID, unixTime(now), trimNote(note, 500), id)
	if err != nil {
		return Approval{}, fmt.Errorf("reject request: %w", err)
	}
	if affected, _ := res.RowsAffected(); affected != 1 {
		return Approval{}, stateError(ErrConflict, "审批状态已变化，请刷新后重试")
	}
	if err := s.Store.appendAudit(ctx, tx, actor, "approval.reject", "approval", id,
		"rejected", map[string]any{"requested_by": approval.RequestedBy.Username},
		true); err != nil {
		return Approval{}, err
	}
	if err := tx.Commit(); err != nil {
		return Approval{}, fmt.Errorf("commit rejection: %w", err)
	}
	return s.GetApproval(ctx, actor, id)
}

func (s *Service) Cancel(ctx context.Context, actor User, id string) (Approval, error) {
	tx, err := s.Store.DB().BeginTx(ctx, nil)
	if err != nil {
		return Approval{}, fmt.Errorf("begin cancellation: %w", err)
	}
	defer tx.Rollback()
	approval, err := scanApproval(tx.QueryRowContext(ctx, approvalSelect+` WHERE a.id = ?`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Approval{}, ErrNotFound
		}
		return Approval{}, err
	}
	if approval.RequestedBy.ID != actor.ID {
		return Approval{}, ErrForbidden
	}
	if approval.Status != statusPending {
		return Approval{}, stateError(ErrConflict, "只有待审批申请可以撤回")
	}
	now := s.Now().UTC()
	if !now.Before(approval.ExpiresAt) {
		return Approval{}, stateError(ErrExpired, "审批已过期，无需撤回")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE approvals SET status = 'cancelled' WHERE id = ?`, id); err != nil {
		return Approval{}, fmt.Errorf("cancel request: %w", err)
	}
	if err := s.Store.appendAudit(ctx, tx, actor, "approval.cancel", "approval", id,
		"cancelled", map[string]any{"action": approval.Action}, true); err != nil {
		return Approval{}, err
	}
	if err := tx.Commit(); err != nil {
		return Approval{}, fmt.Errorf("commit cancellation: %w", err)
	}
	return s.GetApproval(ctx, actor, id)
}

func (s *Service) Execute(ctx context.Context, actor User, id string) (Approval, error) {
	if actor.Role != roleAdmin {
		return Approval{}, ErrForbidden
	}
	tx, err := s.Store.DB().BeginTx(ctx, nil)
	if err != nil {
		return Approval{}, fmt.Errorf("begin execution: %w", err)
	}
	defer tx.Rollback()
	approval, err := scanApproval(tx.QueryRowContext(ctx, approvalSelect+` WHERE a.id = ?`, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Approval{}, ErrNotFound
		}
		return Approval{}, err
	}
	now := s.Now().UTC()
	if approval.Status != statusApproved {
		return Approval{}, stateError(ErrConflict, "审批单当前状态为 %s，不能执行", approval.Status)
	}
	if approval.ApprovalExpiresAt == nil || !now.Before(*approval.ApprovalExpiresAt) {
		if err := s.expireApprovalTx(ctx, tx, approval, "approved"); err != nil {
			return Approval{}, err
		}
		if err := tx.Commit(); err != nil {
			return Approval{}, fmt.Errorf("commit execution expiry: %w", err)
		}
		return Approval{}, stateError(ErrExpired, "审批已过期，原动作未执行，请重新发起申请")
	}
	if approval.RequestedBy.ID != actor.ID {
		return Approval{}, stateError(ErrForbidden, "只有原申请人可以执行已审批动作")
	}
	if approval.ApprovedBy == nil || approval.ApprovedBy.ID == approval.RequestedBy.ID {
		return Approval{}, stateError(ErrForbidden, "审批人无效，职责分离校验失败")
	}
	if err := s.applyAction(ctx, tx, actor, approval); err != nil {
		return Approval{}, err
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE approvals SET status = 'executed', executed_by = ?, executed_at = ?
		WHERE id = ? AND status = 'approved'`, actor.ID, unixTime(now), id)
	if err != nil {
		return Approval{}, fmt.Errorf("mark approval executed: %w", err)
	}
	if affected, _ := res.RowsAffected(); affected != 1 {
		return Approval{}, stateError(ErrConflict, "审批状态已变化，请刷新后重试")
	}
	if err := s.Store.appendAudit(ctx, tx, actor, "approval.execute", "approval", id,
		"executed", map[string]any{
			"action": approval.Action, "target_id": approval.TargetID,
			"approved_by": approval.ApprovedBy.Username,
		}, true); err != nil {
		return Approval{}, err
	}
	if err := tx.Commit(); err != nil {
		return Approval{}, fmt.Errorf("commit execution: %w", err)
	}
	return s.GetApproval(ctx, actor, id)
}

func (s *Service) applyAction(ctx context.Context, tx *sql.Tx, actor User, approval Approval) error {
	switch approval.Action {
	case ActionDestroyKey:
		res, err := tx.ExecContext(ctx, `
			UPDATE keys SET status = 'destroyed', destroyed_at = ?, destroyed_by = ?
			WHERE id = ? AND status = 'active'`,
			unixTime(s.Now().UTC()), actor.ID, approval.TargetID)
		if err != nil {
			return fmt.Errorf("destroy key: %w", err)
		}
		if affected, _ := res.RowsAffected(); affected != 1 {
			return stateError(ErrConflict, "密钥已销毁或状态已变化")
		}
	case ActionShortenRotation:
		var payload map[string]any
		if err := json.Unmarshal([]byte(approval.Payload), &payload); err != nil {
			return stateError(ErrConflict, "审批单内容损坏")
		}
		days, err := payloadInt(payload, "window_days")
		if err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `
			UPDATE keys SET rotation_window_days = ?
			WHERE id = ? AND status = 'active' AND rotation_window_days > ?`,
			days, approval.TargetID, days)
		if err != nil {
			return fmt.Errorf("shorten rotation window: %w", err)
		}
		if affected, _ := res.RowsAffected(); affected != 1 {
			return stateError(ErrConflict, "轮换窗口已变化，不能再按原申请缩短")
		}
	case ActionDisableAudit:
		res, err := tx.ExecContext(ctx, `
			UPDATE settings SET value = 'false', updated_at = ?, updated_by = ?
			WHERE name = ? AND value = 'true'`,
			unixTime(s.Now().UTC()), actor.ID, auditDisabledSetting)
		if err != nil {
			return fmt.Errorf("disable audit: %w", err)
		}
		if affected, _ := res.RowsAffected(); affected != 1 {
			return stateError(ErrConflict, "审计已关闭或状态已变化")
		}
	default:
		return stateError(ErrConflict, "未知动作，无法执行")
	}
	return nil
}
