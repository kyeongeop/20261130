package console

import (
	"context"
	"fmt"
)

func (s *Service) EnableAudit(ctx context.Context, actor User) (bool, error) {
	if actor.Role != roleAdmin {
		return false, ErrForbidden
	}
	tx, err := s.Store.DB().BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin audit enable: %w", err)
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `
		UPDATE settings SET value = 'true', updated_at = ?, updated_by = ?
		WHERE name = ? AND value = 'false'`,
		unixTime(s.Now().UTC()), actor.ID, auditDisabledSetting)
	if err != nil {
		return false, fmt.Errorf("enable audit: %w", err)
	}
	if affected, _ := res.RowsAffected(); affected != 1 {
		return false, stateError(ErrConflict, "审计已经处于开启状态")
	}
	if err := s.Store.appendAudit(ctx, tx, actor, ActionEnableAudit, "setting",
		auditDisabledSetting, "executed", map[string]any{"source": "direct_safe_action"}, true); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit audit enable: %w", err)
	}
	return true, nil
}
