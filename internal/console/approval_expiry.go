package console

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

func (s *Service) expireStale(ctx context.Context) error {
	tx, err := s.Store.DB().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin expiry sweep: %w", err)
	}
	defer tx.Rollback()

	now := s.Now().UTC()
	rows, err := tx.QueryContext(ctx, `
		SELECT a.id, a.action, a.target_id, a.status, a.requested_by, u.username
		FROM approvals a JOIN users u ON u.id = a.requested_by
		WHERE (a.status = 'pending' AND a.expires_at <= ?)
		   OR (a.status = 'approved' AND a.approval_expires_at <= ?)`,
		unixTime(now), unixTime(now))
	if err != nil {
		return fmt.Errorf("find expired approvals: %w", err)
	}
	type expired struct {
		id        string
		action    string
		targetID  string
		oldStatus string
		requester User
	}
	var expiredRows []expired
	for rows.Next() {
		var item expired
		if err := rows.Scan(&item.id, &item.action, &item.targetID, &item.oldStatus,
			&item.requester.ID, &item.requester.Username); err != nil {
			rows.Close()
			return fmt.Errorf("scan expired approval: %w", err)
		}
		expiredRows = append(expiredRows, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("iterate expired approvals: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close expired approvals: %w", err)
	}

	for _, item := range expiredRows {
		res, err := tx.ExecContext(ctx, `
			UPDATE approvals SET status = 'expired' WHERE id = ? AND status = ?`,
			item.id, item.oldStatus)
		if err != nil {
			return fmt.Errorf("expire approval: %w", err)
		}
		if affected, _ := res.RowsAffected(); affected == 0 {
			continue
		}
		if err := s.Store.appendAudit(ctx, tx, item.requester, "approval.expire",
			"approval", item.id, "expired", map[string]any{
				"action": item.action, "target_id": item.targetID,
				"previous_status": item.oldStatus,
			}, true); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit expiry sweep: %w", err)
	}
	return nil
}

func (s *Service) expireApprovalTx(ctx context.Context, tx *sql.Tx, approval Approval, oldStatus string) error {
	res, err := tx.ExecContext(ctx, `
		UPDATE approvals SET status = 'expired' WHERE id = ? AND status = ?`,
		approval.ID, oldStatus)
	if err != nil {
		return fmt.Errorf("expire approval: %w", err)
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		return stateError(ErrConflict, "审批状态已变化，请刷新后重试")
	}
	requester := User{ID: approval.RequestedBy.ID, Username: approval.RequestedBy.Username}
	return s.Store.appendAudit(ctx, tx, requester, "approval.expire", "approval",
		approval.ID, "expired", map[string]any{
			"action": approval.Action, "target_id": approval.TargetID,
			"previous_status": oldStatus,
		}, true)
}

func trimNote(note string, max int) string {
	note = strings.TrimSpace(note)
	runes := []rune(note)
	if len(runes) > max {
		runes = runes[:max]
	}
	return string(runes)
}
