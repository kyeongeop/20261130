package console

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

type Server struct {
	service       *Service
	store         *Store
	logger        *slog.Logger
	secureCookies bool
}

func NewServer(service *Service, logger *slog.Logger, secureCookies bool) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{
		service:       service,
		store:         service.Store,
		logger:        logger,
		secureCookies: secureCookies,
	}
}

type sessionContextKey struct{}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("GET /assets/{name}", s.handleAsset)
	mux.HandleFunc("GET /healthz", s.handleHealth)

	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.Handle("POST /api/logout", s.withAuth(http.HandlerFunc(s.handleLogout)))
	mux.Handle("GET /api/me", s.withAuth(http.HandlerFunc(s.handleMe)))
	mux.Handle("GET /api/state", s.withAuth(http.HandlerFunc(s.handleState)))
	mux.Handle("GET /api/keys", s.withAuth(http.HandlerFunc(s.handleKeys)))
	mux.Handle("POST /api/keys/{id}/rotate", s.withAuth(http.HandlerFunc(s.handleRotateKey)))
	mux.Handle("GET /api/approvals", s.withAuth(http.HandlerFunc(s.handleApprovals)))
	mux.Handle("POST /api/approvals", s.withAuth(http.HandlerFunc(s.handleCreateApproval)))
	mux.Handle("POST /api/approvals/{id}/approve", s.withAuth(http.HandlerFunc(s.handleApprove)))
	mux.Handle("POST /api/approvals/{id}/reject", s.withAuth(http.HandlerFunc(s.handleReject)))
	mux.Handle("POST /api/approvals/{id}/cancel", s.withAuth(http.HandlerFunc(s.handleCancel)))
	mux.Handle("POST /api/approvals/{id}/execute", s.withAuth(http.HandlerFunc(s.handleExecute)))
	mux.Handle("POST /api/settings/audit/enable", s.withAuth(http.HandlerFunc(s.handleEnableAudit)))
	mux.Handle("GET /api/audit", s.withAuth(http.HandlerFunc(s.handleAudit)))
	return s.securityHeaders(mux)
}

func (s *Server) withAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("key_console_session")
		if err != nil || cookie.Value == "" {
			writeAPIError(w, http.StatusUnauthorized, "authentication_required", "请先登录")
			return
		}
		session, err := s.store.Session(r.Context(), cookie.Value)
		if err != nil {
			if errors.Is(err, ErrExpired) || errors.Is(err, ErrNotFound) {
				writeAPIError(w, http.StatusUnauthorized, "authentication_required", "会话已过期，请重新登录")
				return
			}
			s.serverError(w, r, err)
			return
		}
		ctx := context.WithValue(r.Context(), sessionContextKey{}, session)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func sessionFrom(r *http.Request) Session {
	session, _ := r.Context().Value(sessionContextKey{}).(Session)
	return session
}

func (s *Server) requireCSRF(w http.ResponseWriter, r *http.Request, session Session) bool {
	provided := r.Header.Get("X-CSRF-Token")
	if provided == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(session.CSRFToken)) != 1 {
		writeAPIError(w, http.StatusForbidden, "csrf_failed", "请求校验失败，请刷新页面后重试")
		return false
	}
	return true
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		if s.secureCookies {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := readJSON(w, r, &input); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_json", "登录请求格式错误")
		return
	}
	user, err := s.store.Authenticate(r.Context(), input.Username, input.Password)
	if err != nil {
		if errors.Is(err, ErrForbidden) {
			writeAPIError(w, http.StatusUnauthorized, "invalid_credentials", "用户名或密码错误")
			return
		}
		s.serverError(w, r, err)
		return
	}
	token, csrf, expiresAt, err := s.store.CreateSession(r.Context(), user.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	_ = s.store.CleanupExpiredSessions(r.Context())
	http.SetCookie(w, &http.Cookie{
		Name:     "key_console_session",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.secureCookies,
		SameSite: http.SameSiteStrictMode,
		Expires:  time.Unix(expiresAt, 0),
		MaxAge:   int(sessionTTL.Seconds()),
	})
	writeJSON(w, http.StatusOK, LoginResult{User: user, CSRFToken: csrf})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	session := sessionFrom(r)
	if !s.requireCSRF(w, r, session) {
		return
	}
	cookie, _ := r.Cookie("key_console_session")
	if cookie != nil {
		_ = s.store.DeleteSession(r.Context(), cookie.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name: "key_console_session", Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.secureCookies, SameSite: http.SameSiteStrictMode,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	session := sessionFrom(r)
	writeJSON(w, http.StatusOK, LoginResult{User: session.User, CSRFToken: session.CSRFToken})
}
