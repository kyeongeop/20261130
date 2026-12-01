package web

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"strings"
	"time"

	"keyrotationconsole/internal/rotation"
)

//go:embed static
var assets embed.FS

type Server struct {
	service *rotation.Service
	handler http.Handler
}

func New(service *rotation.Service) *Server {
	server := &Server{service: service}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", server.health)
	mux.HandleFunc("GET /api/state", server.state)
	mux.HandleFunc("POST /api/rotations", server.startRotation)
	mux.HandleFunc("POST /api/rotations/{id}/finalize", server.finalizeRotation)
	mux.HandleFunc("POST /api/rotations/{id}/resume", server.resumeRotation)
	mux.HandleFunc("PATCH /api/consumers/{id}/health", server.setConsumerHealth)
	mux.HandleFunc("GET /api/consumers/{id}/keys", server.consumerKeyring)
	mux.Handle("GET /static/", http.StripPrefix("/static/", staticHandler()))
	mux.HandleFunc("GET /", server.index)
	server.handler = securityHeaders(logging(mux))
	return server
}

func (s *Server) Handler() http.Handler {
	return s.handler
}

func staticHandler() http.Handler {
	sub, err := fs.Sub(assets, "static")
	if err != nil {
		panic(err)
	}
	return http.FileServer(http.FS(sub))
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "接口不存在")
		return
	}
	content, err := assets.ReadFile("static/index.html")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "控制台资源不可用")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(content)
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	state, err := s.service.State(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, state)
}

type startRequest struct {
	BatchSize      *int `json:"batchSize"`
	ObserveSeconds *int `json:"observeSeconds"`
}

func (s *Server) startRotation(w http.ResponseWriter, r *http.Request) {
	var request startRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	options := rotation.StartOptions{BatchSize: 2, ObserveSeconds: 30}
	if request.BatchSize != nil {
		options.BatchSize = *request.BatchSize
	}
	if request.ObserveSeconds != nil {
		options.ObserveSeconds = *request.ObserveSeconds
	}
	if options.BatchSize < 1 || options.BatchSize > 1000 {
		writeError(w, http.StatusBadRequest, "每批消费者数必须在 1 到 1000 之间")
		return
	}
	if options.ObserveSeconds < 0 || options.ObserveSeconds > 86400 {
		writeError(w, http.StatusBadRequest, "观察窗口必须在 0 到 86400 秒之间")
		return
	}
	result, err := s.service.StartRotation(r.Context(), options)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.writeMutation(w, r.Context(), http.StatusCreated, result)
}

func (s *Server) finalizeRotation(w http.ResponseWriter, r *http.Request) {
	result, err := s.service.FinalizeRotation(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	s.writeMutation(w, r.Context(), http.StatusOK, result)
}

func (s *Server) resumeRotation(w http.ResponseWriter, r *http.Request) {
	result, err := s.service.ResumeRotation(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	s.writeMutation(w, r.Context(), http.StatusOK, result)
}

type healthRequest struct {
	Healthy *bool `json:"healthy"`
}

func (s *Server) setConsumerHealth(w http.ResponseWriter, r *http.Request) {
	var request healthRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if request.Healthy == nil {
		writeError(w, http.StatusBadRequest, "healthy 字段不能为空")
		return
	}
	if err := s.service.SetConsumerHealth(r.Context(), r.PathValue("id"), *request.Healthy); err != nil {
		s.fail(w, err)
		return
	}
	state, err := s.service.State(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (s *Server) consumerKeyring(w http.ResponseWriter, r *http.Request) {
	result, err := s.service.ConsumerKeyring(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) writeMutation(
	w http.ResponseWriter,
	ctx context.Context,
	status int,
	result rotation.Rotation,
) {
	state, err := s.service.State(ctx)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, status, map[string]any{"rotation": result, "state": state})
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, rotation.ErrRotationNotFound),
		errors.Is(err, rotation.ErrConsumerNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, rotation.ErrRotationInProgress),
		errors.Is(err, rotation.ErrObservationNotElapsed),
		errors.Is(err, rotation.ErrRotationNotFailed),
		errors.Is(err, rotation.ErrRotationNotObservable),
		errors.Is(err, rotation.ErrWritersSplit),
		errors.Is(err, rotation.ErrFailedBatchUnhealthy):
		writeError(w, http.StatusConflict, err.Error())
	default:
		log.Printf("request failed: %v", err)
		writeError(w, http.StatusInternalServerError, "操作失败，请查看服务端日志")
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("请求体不能为空")
		}
		return fmt.Errorf("解析请求失败: %w", err)
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return errors.New("请求体只能包含一个 JSON 对象")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		if strings.HasPrefix(r.URL.Path, "/api/") {
			log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
		}
	})
}
