package server

import (
	"embed"
	"encoding/json"
	"io/fs"
	"net/http"

	"logmask/internal/mask"
	"logmask/internal/rules"
)

//go:embed web/*
var webAssets embed.FS

// Server wires the rule store to the HTTP API.
type Server struct {
	store *rules.Store
	mux   *http.ServeMux
}

// New constructs the API and embedded web UI handler.
func New(store *rules.Store) *Server {
	s := &Server{store: store, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/rules/draft", s.handleDraft)
	s.mux.HandleFunc("GET /api/rules/active", s.handleActive)
	s.mux.HandleFunc("POST /api/rules/validate", s.handleValidate)
	s.mux.HandleFunc("PUT /api/rules/draft", s.handleSaveDraft)
	s.mux.HandleFunc("POST /api/rules/publish", s.handlePublish)
	s.mux.HandleFunc("GET /api/versions", s.handleVersions)
	s.mux.HandleFunc("POST /api/versions/{version}/rollback", s.handleRollback)
	s.mux.HandleFunc("POST /api/mask", s.handleMask)

	sub, err := fs.Sub(webAssets, "web")
	if err != nil {
		panic(err)
	}
	s.mux.Handle("GET /", http.FileServer(http.FS(sub)))
}

type stateResponse struct {
	Store  rules.StoreFile `json:"store"`
	Report *rules.Report   `json:"report"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	state := s.store.State()
	report := rules.Validate(state.Draft)
	writeJSON(w, http.StatusOK, stateResponse{Store: state, Report: report})
}

func (s *Server) handleDraft(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"rules": s.store.DraftRules()})
}

func (s *Server) handleActive(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"rules":   s.store.ActiveRules(),
		"version": s.store.State().ActiveVer,
	})
}

type rulesPayload struct {
	Rules []rules.Rule `json:"rules"`
}

func (s *Server) handleValidate(w http.ResponseWriter, r *http.Request) {
	var payload rulesPayload
	if !decode(w, r, &payload) {
		return
	}
	writeJSON(w, http.StatusOK, rules.Validate(payload.Rules))
}

type saveResponse struct {
	Report *rules.Report `json:"report"`
	Saved  bool          `json:"saved"`
}

func (s *Server) handleSaveDraft(w http.ResponseWriter, r *http.Request) {
	var payload rulesPayload
	if !decode(w, r, &payload) {
		return
	}
	if payload.Rules == nil {
		payload.Rules = []rules.Rule{}
	}
	report, err := s.store.SaveDraft(payload.Rules)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "PERSIST_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saveResponse{Report: report, Saved: true})
}

type publishRequest struct {
	Note string `json:"note"`
}

type publishResponse struct {
	Report        *rules.Report `json:"report"`
	ActiveVersion int           `json:"activeVersion"`
}

func (s *Server) handlePublish(w http.ResponseWriter, r *http.Request) {
	var req publishRequest
	if !decode(w, r, &req) {
		return
	}
	report, err := s.store.Publish(req.Note)
	if err == rules.ErrNotPublishable {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
			"error":  "NOT_PUBLISHABLE",
			"report": report,
		})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "PERSIST_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, publishResponse{
		Report: report, ActiveVersion: s.store.State().ActiveVer,
	})
}

func (s *Server) handleVersions(w http.ResponseWriter, r *http.Request) {
	state := s.store.State()
	writeJSON(w, http.StatusOK, map[string]any{
		"activeVersion": state.ActiveVer,
		"snapshots":     state.Snapshots,
	})
}

func (s *Server) handleRollback(w http.ResponseWriter, r *http.Request) {
	version, err := parseVersion(r.PathValue("version"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "VERSION_INVALID", err.Error())
		return
	}
	report, err := s.store.Rollback(version)
	if err != nil {
		writeError(w, http.StatusNotFound, "ROLLBACK_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"report": report})
}

type maskRequest struct {
	Entry any          `json:"entry"`
	Rules []rules.Rule `json:"rules,omitempty"`
}

func (s *Server) handleMask(w http.ResponseWriter, r *http.Request) {
	var req maskRequest
	if !decode(w, r, &req) {
		return
	}
	ruleSet := req.Rules
	if ruleSet == nil {
		ruleSet = s.store.ActiveRules()
	}
	result := mask.Apply(req.Entry, ruleSet)
	writeJSON(w, http.StatusOK, map[string]any{"result": result})
}

func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		writeError(w, http.StatusBadRequest, "JSON_INVALID", "请求体不是合法 JSON: "+err.Error())
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(body)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"error": code, "message": message})
}
