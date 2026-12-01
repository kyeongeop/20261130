// Package httpapi exposes the dependency console over HTTP.
package httpapi

import (
	"encoding/json"
	"net/http"

	"secretrotation/internal/graph"
	"secretrotation/internal/ingest"
	"secretrotation/internal/model"
	"secretrotation/internal/store"
)

// Server holds the shared store and registered HTTP routes.
type Server struct {
	store *store.Store
	mux   *http.ServeMux
}

// NewServer wires all routes onto one process-local HTTP server.
func NewServer(st *store.Store) *Server {
	s := &Server{store: st, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

type ingestResponse struct {
	Received    int      `json:"received"`
	Stored      int      `json:"stored"`
	Skipped     int      `json:"skipped_duplicates"`
	EvidenceIDs []string `json:"evidence_ids"`
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	_, evidence, err := ingest.ParseConfig(readBody(r))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.storeAndRespond(w, evidence)
}

func (s *Server) handleDeployment(w http.ResponseWriter, r *http.Request) {
	_, evidence, err := ingest.ParseDeployment(readBody(r))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.storeAndRespond(w, evidence)
}

func (s *Server) handleRuntime(w http.ResponseWriter, r *http.Request) {
	_, evidence, err := ingest.ParseRuntime(readBody(r))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.storeAndRespond(w, evidence)
}

func (s *Server) storeAndRespond(w http.ResponseWriter, evidence []model.Evidence) {
	resp := ingestResponse{Received: len(evidence)}
	for _, ev := range evidence {
		stored, err := s.store.AddEvidence(ev)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		if stored {
			resp.Stored++
			resp.EvidenceIDs = append(resp.EvidenceIDs, ev.ID)
		} else {
			resp.Skipped++
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) loadGraph() (model.Graph, error) {
	evidence, err := s.store.AllEvidence()
	if err != nil {
		return model.Graph{}, err
	}
	return graph.Build(evidence), nil
}

func (s *Server) handleGraph(w http.ResponseWriter, _ *http.Request) {
	g, err := s.loadGraph()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, g)
}

func (s *Server) handleImpact(w http.ResponseWriter, r *http.Request) {
	secret := r.URL.Query().Get("secret")
	if secret == "" {
		writeError(w, http.StatusBadRequest, errMissingSecret)
		return
	}
	g, err := s.loadGraph()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, graph.Impact(g, secret))
}

func (s *Server) handleEvidence(w http.ResponseWriter, r *http.Request) {
	var (
		evidence []model.Evidence
		err      error
	)
	switch secret := r.URL.Query().Get("secret"); {
	case secret != "":
		evidence, err = s.store.EvidenceForSecret(secret)
	case r.URL.Query().Get("service") != "":
		evidence, err = s.store.EvidenceForService(r.URL.Query().Get("service"))
	default:
		evidence, err = s.store.AllEvidence()
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, evidence)
}

func (s *Server) handleReset(w http.ResponseWriter, _ *http.Request) {
	if err := s.store.Reset(); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "reset"})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
