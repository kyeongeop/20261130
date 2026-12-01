package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
)

// Handler 持有服务依赖并注册全部 HTTP 路由。
type Handler struct {
	service *Service
	store   *Store
}

func NewHandler(service *Service, store *Store) *Handler {
	return &Handler{service: service, store: store}
}

func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/rules", h.listRules)
	mux.HandleFunc("POST /api/rules", h.saveRule)
	mux.HandleFunc("GET /api/rules/{id}", h.getRule)
	mux.HandleFunc("GET /api/samples", h.listSamples)
	mux.HandleFunc("POST /api/samples", h.saveSample)
	mux.HandleFunc("DELETE /api/samples/{id}", h.deleteSample)
	mux.HandleFunc("POST /api/test-runs", h.runTests)
	mux.HandleFunc("GET /api/test-runs", h.listRuns)
	mux.HandleFunc("GET /api/test-runs/{id}", h.getRun)
	mux.Handle("GET /", http.FileServer(http.Dir("web")))
	return logging(mux)
}

func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Printf("%s %s", r.Method, r.URL.Path)
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("写入响应失败: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func decodeBody(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func (h *Handler) listRules(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.store.Snapshot().Rules)
}

func (h *Handler) getRule(w http.ResponseWriter, r *http.Request) {
	rule, err := h.store.GetRule(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, rule)
}

func (h *Handler) saveRule(w http.ResponseWriter, r *http.Request) {
	var rule Rule
	if err := decodeBody(r, &rule); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	rule.Name = strings.TrimSpace(rule.Name)
	rule.Pattern = strings.TrimSpace(rule.Pattern)
	if rule.Name == "" || rule.Pattern == "" {
		writeError(w, http.StatusBadRequest, errors.New("规则名称与正则表达式不能为空"))
		return
	}
	saved, err := h.store.SaveRule(rule)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (h *Handler) listSamples(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.store.Snapshot().Samples)
}

func (h *Handler) saveSample(w http.ResponseWriter, r *http.Request) {
	var sample Sample
	if err := decodeBody(r, &sample); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	sample.Input = strings.TrimSpace(sample.Input)
	if sample.Input == "" {
		writeError(w, http.StatusBadRequest, errors.New("样本输入不能为空"))
		return
	}
	switch sample.Kind {
	case SamplePositive, SampleNegative, SampleBoundary:
	default:
		writeError(w, http.StatusBadRequest, errors.New("样本类型必须是 positive、negative 或 boundary"))
		return
	}
	saved, err := h.store.SaveSample(sample)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (h *Handler) deleteSample(w http.ResponseWriter, r *http.Request) {
	if err := h.store.DeleteSample(r.PathValue("id")); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrNotFound) {
			status = http.StatusNotFound
		}
		writeError(w, status, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) runTests(w http.ResponseWriter, r *http.Request) {
	var req RunRequest
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	run, err := h.service.RunTests(req)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, ErrNotFound) {
			status = http.StatusNotFound
		}
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (h *Handler) listRuns(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.store.Snapshot().Runs)
}

func (h *Handler) getRun(w http.ResponseWriter, r *http.Request) {
	run, err := h.store.GetRun(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}
