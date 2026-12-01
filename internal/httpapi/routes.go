package httpapi

import (
	"errors"
	"io"
	"net/http"
)

var errMissingSecret = errors.New("query parameter 'secret' is required")

func (s *Server) routes() {
	s.mux.HandleFunc("GET /health", s.handleHealth)
	s.mux.HandleFunc("POST /api/evidence/config", s.handleConfig)
	s.mux.HandleFunc("POST /api/evidence/deployment", s.handleDeployment)
	s.mux.HandleFunc("POST /api/evidence/runtime", s.handleRuntime)
	s.mux.HandleFunc("GET /api/evidence", s.handleEvidence)
	s.mux.HandleFunc("GET /api/graph", s.handleGraph)
	s.mux.HandleFunc("GET /api/impact", s.handleImpact)
	s.mux.HandleFunc("POST /api/reset", s.handleReset)
	s.mux.Handle("GET /", consoleHandler())
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func readBody(r *http.Request) []byte {
	body, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	if err != nil {
		return nil
	}
	return body
}
