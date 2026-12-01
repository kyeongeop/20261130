package api

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"keyconsole/internal/engine"
	"keyconsole/internal/notify"
	"keyconsole/internal/store"
)

// AcknowledgeRequest carries the owner credential and requested silence.
type AcknowledgeRequest struct {
	Owner      string `json:"owner"`
	OwnerToken string `json:"ownerToken"`
	SilenceSec int64  `json:"silenceSec"`
}

// AcknowledgeResponse reports the granted silence window and the cap.
type AcknowledgeResponse struct {
	KeyID        int64     `json:"keyId"`
	Owner        string    `json:"owner"`
	RequestedSec int64     `json:"requestedSec"`
	GrantedSec   int64     `json:"grantedSec"`
	SilenceUntil time.Time `json:"silenceUntil"`
	CapSec       int64     `json:"onePeriodCapSec"`
	Clamped      bool      `json:"clampedToCap"`
}

func (s *Server) acknowledge(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req AcknowledgeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if req.Owner == "" || req.OwnerToken == "" {
		writeError(w, http.StatusBadRequest, "owner and ownerToken are required")
		return
	}
	if req.SilenceSec < 0 {
		writeError(w, http.StatusBadRequest, "silenceSec must be non-negative")
		return
	}

	key, err := s.store.GetKey(id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "key not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	requested := time.Duration(req.SilenceSec) * time.Second
	ack, err := s.engine.Acknowledge(id, req.Owner, req.OwnerToken, requested)
	if errors.Is(err, engine.ErrInvalidToken) {
		writeError(w, http.StatusUnauthorized, "owner token verification failed")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	capSec := int64(notify.SilenceCap(key.Severity).Seconds())
	writeJSON(w, http.StatusCreated, AcknowledgeResponse{
		KeyID:        ack.KeyID,
		Owner:        ack.Owner,
		RequestedSec: ack.RequestedSec,
		GrantedSec:   ack.GrantedSec,
		SilenceUntil: ack.SilenceUntil,
		CapSec:       capSec,
		Clamped:      req.SilenceSec > capSec,
	})
}

func (s *Server) getSilence(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	if _, err := s.store.GetKey(id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "key not found")
		return
	}
	status, err := s.engine.SilenceStatusFor(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// PlanPointResponse is one entry of the generated reminder plan.
type PlanPointResponse struct {
	At    time.Time `json:"at"`
	Kind  string    `json:"kind"`
	Label string    `json:"label"`
}

// PlanResponse includes the inputs and the generated reminder schedule.
type PlanResponse struct {
	KeyID            int64               `json:"keyId"`
	Severity         string              `json:"severity"`
	ExpiresAt        time.Time           `json:"expiresAt"`
	RotationLeadSec  int64               `json:"rotationLeadSec"`
	RotationDeadline time.Time           `json:"rotationDeadline"`
	SilenceCapSec    int64               `json:"silenceCapSec"`
	Points           []PlanPointResponse `json:"points"`
}

func (s *Server) getPlan(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	key, err := s.store.GetKey(id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "key not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	lead := time.Duration(key.RotationLeadSec) * time.Second
	points := notify.BuildPlan(key.ExpiresAt, lead, key.Severity)
	resp := PlanResponse{
		KeyID:            key.ID,
		Severity:         key.Severity,
		ExpiresAt:        key.ExpiresAt,
		RotationLeadSec:  key.RotationLeadSec,
		RotationDeadline: notify.RotationDeadline(key.ExpiresAt, lead),
		SilenceCapSec:    int64(notify.SilenceCap(key.Severity).Seconds()),
		Points:           make([]PlanPointResponse, 0, len(points)),
	}
	for _, p := range points {
		resp.Points = append(resp.Points, PlanPointResponse{At: p.At, Kind: p.Kind, Label: p.Label})
	}
	writeJSON(w, http.StatusOK, resp)
}

// ReminderResponse is the persisted reminder view used by the console.
type ReminderResponse struct {
	ID          int64      `json:"id"`
	KeyID       int64      `json:"keyId"`
	Kind        string     `json:"kind"`
	Status      string     `json:"status"`
	ScheduledAt time.Time  `json:"scheduledAt"`
	DeliveredAt *time.Time `json:"deliveredAt,omitempty"`
	Message     string     `json:"message"`
}

func (s *Server) getReminders(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	if _, err := s.store.GetKey(id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "key not found")
		return
	}
	reminders, err := s.store.ListRemindersByKey(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]ReminderResponse, 0, len(reminders))
	for _, rem := range reminders {
		item := ReminderResponse{
			ID:          rem.ID,
			KeyID:       rem.KeyID,
			Kind:        rem.Kind,
			Status:      rem.Status,
			ScheduledAt: rem.ScheduledAt,
			Message:     rem.Message,
		}
		if rem.DeliveredAt.Valid {
			t := rem.DeliveredAt.Time
			item.DeliveredAt = &t
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) listNotifications(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 500 {
			limit = n
		}
	}
	reminders, err := s.store.ListNotifications(limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]ReminderResponse, 0, len(reminders))
	for _, rem := range reminders {
		item := ReminderResponse{
			ID:          rem.ID,
			KeyID:       rem.KeyID,
			Kind:        rem.Kind,
			Status:      rem.Status,
			ScheduledAt: rem.ScheduledAt,
			Message:     rem.Message,
		}
		if rem.DeliveredAt.Valid {
			t := rem.DeliveredAt.Time
			item.DeliveredAt = &t
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, out)
}
