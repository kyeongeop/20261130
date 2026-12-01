package main

import (
	"encoding/json"
	"errors"
	"net/http"
)

type server struct {
	store *Store
	mux   *http.ServeMux
}

func newServer(store *Store) *server {
	s := &server{store: store, mux: http.NewServeMux()}
	s.mux.HandleFunc("PUT /api/packages/{pkg}/versions/{ver}", s.putVersion)
	s.mux.HandleFunc("GET /api/packages/{pkg}/versions", s.listVersions)
	s.mux.HandleFunc("GET /api/packages/{pkg}/versions/{ver}", s.getVersion)
	s.mux.HandleFunc("POST /api/packages/{pkg}/releases", s.createRelease)
	s.mux.HandleFunc("GET /api/packages/{pkg}/releases", s.listReleases)
	s.mux.HandleFunc("GET /api/releases/{id}", s.getRelease)
	s.mux.HandleFunc("POST /api/releases/{id}/ack", s.ackRelease)
	s.mux.HandleFunc("POST /api/releases/{id}/rollback", s.rollbackRelease)
	s.mux.HandleFunc("POST /api/nodes/register", s.registerNode)
	s.mux.HandleFunc("GET /api/nodes", s.listNodes)
	return s
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	switch {
	case errors.Is(err, errBadInput):
		code = http.StatusBadRequest
	case errors.Is(err, errNotFound):
		code = http.StatusNotFound
	case errors.Is(err, errAlreadyExists), errors.Is(err, errConflict):
		code = http.StatusConflict
	}
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func decodeBody(w http.ResponseWriter, r *http.Request, v any) bool {
	defer r.Body.Close()
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeErr(w, errors.Join(errBadInput, err))
		return false
	}
	return true
}

func (s *server) putVersion(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Files map[string]string `json:"files"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	v, err := s.store.putVersion(r.PathValue("pkg"), r.PathValue("ver"), body.Files)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, v)
}

func (s *server) listVersions(w http.ResponseWriter, r *http.Request) {
	pkg := r.PathValue("pkg")
	out := []*Version{}
	err := s.store.withLock(false, func(st *state) error {
		for _, v := range st.Versions[pkg] {
			out = append(out, v)
		}
		return nil
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	sortVersions(out)
	writeJSON(w, http.StatusOK, out)
}

func (s *server) getVersion(w http.ResponseWriter, r *http.Request) {
	var v *Version
	err := s.store.withLock(false, func(st *state) error {
		v = st.Versions[r.PathValue("pkg")][r.PathValue("ver")]
		if v == nil {
			return errNotFound
		}
		return nil
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}
