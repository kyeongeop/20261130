package console

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

type stateResponse struct {
	User         User       `json:"user"`
	CSRFToken    string     `json:"csrf_token"`
	Keys         []Key      `json:"keys"`
	Approvals    []Approval `json:"approvals"`
	AuditEnabled bool       `json:"audit_enabled"`
	ServerTime   time.Time  `json:"server_time"`
	PendingTTL   int64      `json:"pending_ttl_seconds"`
	ExecutionTTL int64      `json:"execution_ttl_seconds"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	session := sessionFrom(r)
	keys, err := s.store.ListKeys(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	approvals, err := s.service.ListApprovals(r.Context(), session.User)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	enabled, err := s.store.AuditEnabled(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, stateResponse{
		User: session.User, CSRFToken: session.CSRFToken,
		Keys: keys, Approvals: approvals, AuditEnabled: enabled,
		ServerTime:   s.service.Now().UTC(),
		PendingTTL:   int64(s.service.PendingTTL.Seconds()),
		ExecutionTTL: int64(s.service.ExecutionTTL.Seconds()),
	})
}

func (s *Server) handleKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := s.store.ListKeys(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": keys})
}

func (s *Server) handleRotateKey(w http.ResponseWriter, r *http.Request) {
	session := sessionFrom(r)
	if !s.requireCSRF(w, r, session) {
		return
	}
	key, err := s.store.RotateKey(r.Context(), session.User, r.PathValue("id"))
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"key": key, "message": "密钥轮换完成"})
}

func (s *Server) handleApprovals(w http.ResponseWriter, r *http.Request) {
	approvals, err := s.service.ListApprovals(r.Context(), sessionFrom(r).User)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	if status != "" {
		filtered := approvals[:0]
		for _, approval := range approvals {
			if approval.Status == status {
				filtered = append(filtered, approval)
			}
		}
		approvals = filtered
	}
	writeJSON(w, http.StatusOK, map[string]any{"approvals": approvals})
}

func (s *Server) handleCreateApproval(w http.ResponseWriter, r *http.Request) {
	session := sessionFrom(r)
	if !s.requireCSRF(w, r, session) {
		return
	}
	var input CreateApprovalInput
	if err := readJSON(w, r, &input); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_json", "申请内容格式错误")
		return
	}
	approval, err := s.service.CreateApproval(r.Context(), session.User, input)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, ApprovalResult{
		Approval: approval,
		Message:  "申请已创建，必须由另一位管理员审批",
	})
}

func (s *Server) handleApprove(w http.ResponseWriter, r *http.Request) {
	session := sessionFrom(r)
	if !s.requireCSRF(w, r, session) {
		return
	}
	note, err := readOptionalNote(w, r)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_json", "审批备注格式错误")
		return
	}
	approval, err := s.service.Approve(r.Context(), session.User, r.PathValue("id"), note)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ApprovalResult{
		Approval: approval,
		Message:  "审批通过，等待原申请人在有效期内执行",
	})
}

func (s *Server) handleReject(w http.ResponseWriter, r *http.Request) {
	session := sessionFrom(r)
	if !s.requireCSRF(w, r, session) {
		return
	}
	note, err := readOptionalNote(w, r)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_json", "驳回备注格式错误")
		return
	}
	approval, err := s.service.Reject(r.Context(), session.User, r.PathValue("id"), note)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ApprovalResult{Approval: approval, Message: "申请已驳回"})
}

func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	session := sessionFrom(r)
	if !s.requireCSRF(w, r, session) {
		return
	}
	approval, err := s.service.Cancel(r.Context(), session.User, r.PathValue("id"))
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ApprovalResult{Approval: approval, Message: "申请已撤回"})
}

func (s *Server) handleExecute(w http.ResponseWriter, r *http.Request) {
	session := sessionFrom(r)
	if !s.requireCSRF(w, r, session) {
		return
	}
	approval, err := s.service.Execute(r.Context(), session.User, r.PathValue("id"))
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ApprovalResult{Approval: approval, Message: "高风险动作已执行"})
}

func (s *Server) handleEnableAudit(w http.ResponseWriter, r *http.Request) {
	session := sessionFrom(r)
	if !s.requireCSRF(w, r, session) {
		return
	}
	enabled, err := s.service.EnableAudit(r.Context(), session.User)
	if err != nil {
		s.apiError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"audit_enabled": enabled, "message": "审计已开启"})
}

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	result, err := s.store.ListAudit(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DB().PingContext(r.Context()); err != nil {
		writeAPIError(w, http.StatusServiceUnavailable, "database_unavailable", "数据库不可用")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func readJSON(w http.ResponseWriter, r *http.Request, target any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("request body must contain one JSON value")
	}
	return nil
}

func readOptionalNote(w http.ResponseWriter, r *http.Request) (string, error) {
	if r.ContentLength == 0 {
		return "", nil
	}
	var input struct {
		Note string `json:"note"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		return "", err
	}
	return input.Note, nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

type errorEnvelope struct {
	Error apiError `json:"error"`
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeAPIError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorEnvelope{Error: apiError{Code: code, Message: message}})
}

func (s *Server) apiError(w http.ResponseWriter, r *http.Request, err error) {
	status, code := http.StatusBadRequest, "invalid_request"
	switch {
	case errors.Is(err, ErrInvalid):
		status, code = http.StatusBadRequest, "invalid_request"
	case errors.Is(err, ErrForbidden):
		status, code = http.StatusForbidden, "forbidden"
	case errors.Is(err, ErrNotFound):
		status, code = http.StatusNotFound, "not_found"
	case errors.Is(err, ErrConflict):
		status, code = http.StatusConflict, "conflict"
	case errors.Is(err, ErrExpired):
		status, code = http.StatusGone, "approval_expired"
	default:
		s.serverError(w, r, err)
		return
	}
	message := userFacingMessage(err, code)
	writeAPIError(w, status, code, message)
}

func userFacingMessage(err error, code string) string {
	var state *StateError
	if errors.As(err, &state) && state.Message != "" {
		return state.Message
	}
	var validation *ValidationError
	if errors.As(err, &validation) && validation.Message != "" {
		return validation.Message
	}
	switch code {
	case "forbidden":
		return "无权执行此操作"
	case "not_found":
		return "请求的对象不存在"
	default:
		return "请求无法完成"
	}
}

func (s *Server) serverError(w http.ResponseWriter, r *http.Request, err error) {
	s.logger.Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err)
	writeAPIError(w, http.StatusInternalServerError, "internal_error", "服务器内部错误")
}
