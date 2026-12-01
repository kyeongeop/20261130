package rotation

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

type API struct {
	service *Service
	mux     *http.ServeMux
}

func NewAPI(service *Service) *API {
	api := &API{service: service, mux: http.NewServeMux()}
	api.mux.HandleFunc("GET /api/healthz", api.health)
	api.mux.HandleFunc("GET /api/dashboard", api.dashboard)
	api.mux.HandleFunc("GET /dashboard.js", api.dashboardScript)
	api.mux.HandleFunc("GET /", api.dashboardPage)
	api.mux.HandleFunc("POST /api/environments", api.createEnvironment)
	api.mux.HandleFunc("POST /api/environments/{id}/plans", api.installPlan)
	api.mux.HandleFunc("POST /api/environments/{id}/pause", api.pause)
	api.mux.HandleFunc("POST /api/environments/{id}/resume", api.resume)
	api.mux.HandleFunc("POST /api/environments/{id}/rollback", api.rollback)
	api.mux.HandleFunc("POST /api/environments/{id}/rotate-key", api.rotateKey)
	api.mux.HandleFunc("POST /api/plans/copy", api.copyPlan)
	api.mux.HandleFunc("POST /api/sync", api.sync)
	return api
}

func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.mux.ServeHTTP(w, r)
}

func (a *API) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (a *API) dashboard(w http.ResponseWriter, r *http.Request) {
	dashboard, err := a.service.Dashboard(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, dashboard)
}

type createEnvironmentRequest struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (a *API) createEnvironment(w http.ResponseWriter, r *http.Request) {
	var request createEnvironmentRequest
	if err := decodeJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	environment, err := a.service.CreateEnvironment(r.Context(), request.ID, request.Name)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, environment)
}

type installPlanRequest struct {
	ID        string            `json:"id"`
	LineageID string            `json:"lineage_id"`
	Version   int64             `json:"version"`
	Name      string            `json:"name"`
	Steps     []PlanStep        `json:"steps"`
	Metadata  map[string]string `json:"metadata,omitempty"`
}

func (a *API) installPlan(w http.ResponseWriter, r *http.Request) {
	var request installPlanRequest
	if err := decodeJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if request.ID == "" {
		request.ID = newID("plan")
	}
	environment, err := a.service.InstallPlan(r.Context(), r.PathValue("id"), Plan{
		ID:        request.ID,
		LineageID: request.LineageID,
		Version:   request.Version,
		Name:      request.Name,
		Steps:     request.Steps,
		Metadata:  request.Metadata,
		CreatedAt: a.service.now().UTC(),
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, environment)
}

func (a *API) pause(w http.ResponseWriter, r *http.Request) {
	environment, err := a.service.Pause(r.Context(), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, environment)
}

func (a *API) resume(w http.ResponseWriter, r *http.Request) {
	environment, err := a.service.Resume(r.Context(), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, environment)
}

func (a *API) rollback(w http.ResponseWriter, r *http.Request) {
	result, err := a.service.Rollback(r.Context(), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *API) rotateKey(w http.ResponseWriter, r *http.Request) {
	key, err := a.service.RotateKey(r.Context(), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, key)
}

func (a *API) copyPlan(w http.ResponseWriter, r *http.Request) {
	var request CopyPlanRequest
	if err := decodeJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := a.service.CopyPlan(r.Context(), request)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *API) sync(w http.ResponseWriter, r *http.Request) {
	var request SyncRequest
	if err := decodeJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	result, err := a.service.SyncMany(r.Context(), request)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func decodeJSON(r *http.Request, value any) error {
	defer r.Body.Close()
	decoder := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return fmt.Errorf("%w: invalid JSON body: %v", ErrInvalidInput, err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("%w: request body must contain one JSON object", ErrInvalidInput)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeServiceError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, ErrEnvironmentPaused), errors.Is(err, ErrNoRollbackPoint):
		status = http.StatusConflict
	case errors.Is(err, ErrInvalidInput):
		status = http.StatusBadRequest
	}
	message := err.Error()
	if status == http.StatusInternalServerError {
		message = "internal server error"
	}
	writeError(w, status, strings.TrimSpace(message))
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
