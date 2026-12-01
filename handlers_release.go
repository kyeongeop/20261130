package main

import (
	"net/http"
	"sort"
)

func sortVersions(vs []*Version) {
	sort.Slice(vs, func(i, j int) bool { return vs[i].CreatedAt.Before(vs[j].CreatedAt) })
}

func (s *server) createRelease(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Version string   `json:"version"`
		Nodes   []string `json:"nodes"` // 空 = 全量；非空 = 灰度到指定节点
	}
	if !decodeBody(w, r, &body) {
		return
	}
	rel, err := s.store.createRelease(r.PathValue("pkg"), body.Version, body.Nodes, "")
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, rel)
}

func (s *server) listReleases(w http.ResponseWriter, r *http.Request) {
	pkg := r.PathValue("pkg")
	out := []*Release{}
	err := s.store.withLock(false, func(st *state) error {
		for _, rel := range st.Releases {
			if rel.Package == pkg {
				out = append(out, rel)
			}
		}
		return nil
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	writeJSON(w, http.StatusOK, out)
}

func (s *server) getRelease(w http.ResponseWriter, r *http.Request) {
	var rel *Release
	err := s.store.withLock(false, func(st *state) error {
		rel = st.Releases[r.PathValue("id")]
		if rel == nil {
			return errNotFound
		}
		return nil
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rel)
}

func (s *server) ackRelease(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Node   string `json:"node"`
		Digest string `json:"digest"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	rel, err := s.store.ackRelease(r.PathValue("id"), body.Node, body.Digest)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rel)
}

func (s *server) rollbackRelease(w http.ResponseWriter, r *http.Request) {
	rel, err := s.store.rollbackRelease(r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, rel)
}

func (s *server) registerNode(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Node    string `json:"node"`
		Package string `json:"package"`
		Version string `json:"version"`
		Digest  string `json:"digest"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	ns, err := s.store.registerNode(body.Node, body.Package, body.Version, body.Digest)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ns)
}

func (s *server) listNodes(w http.ResponseWriter, r *http.Request) {
	out := []*NodeState{}
	err := s.store.withLock(false, func(st *state) error {
		for _, ns := range st.Nodes {
			out = append(out, ns)
		}
		return nil
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Package != out[j].Package {
			return out[i].Package < out[j].Package
		}
		return out[i].Node < out[j].Node
	})
	writeJSON(w, http.StatusOK, out)
}
