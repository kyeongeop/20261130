// Package api exposes the key rotation console over HTTP using only the
// standard library. It implements the "到期通知" surface: key registration
// with reminder plans, owner acknowledgment with silence caps, the
// notification feed and key rotation.
package api

import (
	"encoding/json"
	"log"
	"net/http"

	"keyconsole/internal/engine"
	"keyconsole/internal/secure"
	"keyconsole/internal/store"
)

// Server holds HTTP dependencies.
type Server struct {
	store     *store.Store
	engine    *engine.Engine
	cipher    *secure.Cipher
	masterKey []byte
	logger    *log.Logger
}

// NewServer wires the HTTP handlers.
func NewServer(st *store.Store, eng *engine.Engine, cipher *secure.Cipher, masterKey []byte, logger *log.Logger) *Server {
	return &Server{store: st, engine: eng, cipher: cipher, masterKey: masterKey, logger: logger}
}

// Handler builds the mux with all console routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("POST /api/v1/keys", s.createKey)
	mux.HandleFunc("GET /api/v1/keys", s.listKeys)
	mux.HandleFunc("GET /api/v1/keys/{id}", s.getKey)
	mux.HandleFunc("GET /api/v1/keys/{id}/plan", s.getPlan)
	mux.HandleFunc("GET /api/v1/keys/{id}/reminders", s.getReminders)
	mux.HandleFunc("POST /api/v1/keys/{id}/acknowledgments", s.acknowledge)
	mux.HandleFunc("GET /api/v1/keys/{id}/silence", s.getSilence)
	mux.HandleFunc("POST /api/v1/keys/{id}/rotate", s.rotateKey)
	mux.HandleFunc("GET /api/v1/notifications", s.listNotifications)
	return mux
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(payload); err != nil {
		http.Error(w, `{"error":"failed to encode response"}`, http.StatusInternalServerError)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}
