package console

import (
	"context"
	"fmt"
	"strings"
)

type AdminSeed struct {
	Username string
	Password string
}

// EnsureAdmins creates the initial administrator set only when the users table
// is empty. It never resets or overwrites existing credentials.
func (s *Store) EnsureAdmins(ctx context.Context, seeds []AdminSeed) ([]User, bool, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return nil, false, fmt.Errorf("count users: %w", err)
	}
	if count > 0 {
		return nil, false, nil
	}
	if len(seeds) < 2 {
		return nil, false, invalid("至少需要两个初始管理员才能启用双人审批")
	}

	seen := make(map[string]struct{}, len(seeds))
	users := make([]User, 0, len(seeds))
	for _, seed := range seeds {
		username := strings.TrimSpace(seed.Username)
		if username == "" {
			return nil, false, invalid("管理员用户名不能为空")
		}
		key := strings.ToLower(username)
		if _, exists := seen[key]; exists {
			return nil, false, invalid("管理员用户名不能重复: %s", username)
		}
		seen[key] = struct{}{}
		hash, err := hashPassword(seed.Password)
		if err != nil {
			return nil, false, err
		}
		users = append(users, User{Username: username, Role: roleAdmin, PasswordHash: hash})
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, fmt.Errorf("begin bootstrap transaction: %w", err)
	}
	defer tx.Rollback()
	now := unixTime(s.Now().UTC())
	for i := range users {
		res, err := tx.ExecContext(ctx, `
			INSERT INTO users(username, password_hash, role, created_at)
			VALUES (?, ?, 'admin', ?)`, users[i].Username, users[i].PasswordHash, now)
		if err != nil {
			return nil, false, fmt.Errorf("create bootstrap admin %s: %w", users[i].Username, err)
		}
		users[i].ID, err = res.LastInsertId()
		if err != nil {
			return nil, false, fmt.Errorf("read bootstrap admin id: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, false, fmt.Errorf("commit bootstrap admins: %w", err)
	}
	return users, true, nil
}

func (s *Store) UserCount(ctx context.Context) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&count)
	return count, err
}
