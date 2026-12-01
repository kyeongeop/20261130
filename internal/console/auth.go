package console

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

func randomToken(bytes int) (string, error) {
	buf := make([]byte, bytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate random token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func hashPassword(password string) (string, error) {
	if len(password) < 12 {
		return "", invalid("密码至少需要 12 个字符")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}
	key, err := pbkdf2.Key(sha256.New, password, salt, passwordHashIterations, 32)
	if err != nil {
		return "", fmt.Errorf("derive password hash: %w", err)
	}
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", passwordHashIterations,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

func verifyPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		return false
	}
	iterations, err := strconv.Atoi(parts[1])
	if err != nil || iterations < 100000 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, iterations, len(want))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}

func tokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func (s *Store) CreateAdmin(ctx context.Context, username, password string) (User, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return User{}, invalid("管理员用户名不能为空")
	}
	hash, err := hashPassword(password)
	if err != nil {
		return User{}, err
	}
	now := s.Now().UTC()
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO users(username, password_hash, role, created_at)
		VALUES (?, ?, 'admin', ?)`, username, hash, unixTime(now))
	if err != nil {
		return User{}, fmt.Errorf("create admin: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return User{}, fmt.Errorf("read admin id: %w", err)
	}
	return User{ID: id, Username: username, Role: roleAdmin, PasswordHash: hash}, nil
}

func (s *Store) GetUser(ctx context.Context, id int64) (User, error) {
	var u User
	err := s.db.QueryRowContext(ctx, `
		SELECT id, username, role, password_hash FROM users WHERE id = ?`, id).
		Scan(&u.ID, &u.Username, &u.Role, &u.PasswordHash)
	if err != nil {
		return User{}, notFound(err)
	}
	return u, nil
}

func (s *Store) Authenticate(ctx context.Context, username, password string) (User, error) {
	var u User
	err := s.db.QueryRowContext(ctx, `
		SELECT id, username, role, password_hash
		FROM users WHERE username = ? COLLATE NOCASE`, strings.TrimSpace(username)).
		Scan(&u.ID, &u.Username, &u.Role, &u.PasswordHash)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return User{}, ErrForbidden
		}
		return User{}, fmt.Errorf("load admin: %w", err)
	}
	if !verifyPassword(u.PasswordHash, password) {
		return User{}, ErrForbidden
	}
	return u, nil
}

func (s *Store) CreateSession(ctx context.Context, userID int64) (rawToken, csrf string, expiresAt int64, err error) {
	rawToken, err = randomToken(32)
	if err != nil {
		return "", "", 0, err
	}
	csrf, err = randomToken(24)
	if err != nil {
		return "", "", 0, err
	}
	now := s.Now().UTC()
	expires := now.Add(sessionTTL)
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO sessions(token_hash, user_id, csrf_token, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?)`,
		tokenHash(rawToken), userID, csrf, unixTime(expires), unixTime(now))
	if err != nil {
		return "", "", 0, fmt.Errorf("create session: %w", err)
	}
	return rawToken, csrf, unixTime(expires), nil
}

func (s *Store) Session(ctx context.Context, rawToken string) (Session, error) {
	var session Session
	var expiry int64
	err := s.db.QueryRowContext(ctx, `
		SELECT u.id, u.username, u.role, u.password_hash, s.csrf_token, s.expires_at
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = ?`, tokenHash(rawToken)).
		Scan(&session.User.ID, &session.User.Username, &session.User.Role,
			&session.User.PasswordHash, &session.CSRFToken, &expiry)
	if err != nil {
		return Session{}, notFound(err)
	}
	if !s.Now().UTC().Before(fromUnix(expiry)) {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash(rawToken))
		return Session{}, ErrExpired
	}
	session.ExpiresAt = fromUnix(expiry)
	return session, nil
}

func (s *Store) DeleteSession(ctx context.Context, rawToken string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash(rawToken))
	return err
}

func (s *Store) CleanupExpiredSessions(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, unixTime(s.Now().UTC()))
	return err
}
