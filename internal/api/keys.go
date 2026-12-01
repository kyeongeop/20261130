package api

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"keyconsole/internal/engine"
	"keyconsole/internal/notify"
	"keyconsole/internal/secure"
	"keyconsole/internal/store"
)

// CreateKeyRequest is the payload for registering a managed key.
type CreateKeyRequest struct {
	Name            string `json:"name"`
	Owner           string `json:"owner"`
	Secret          string `json:"secret"`
	Severity        string `json:"severity"`
	RotationLeadSec int64  `json:"rotationLeadSec"`
	ExpiresAt       string `json:"expiresAt"`
}

// KeyResponse is the external view of a key, never exposing the secret.
type KeyResponse struct {
	ID               int64      `json:"id"`
	Name             string     `json:"name"`
	Owner            string     `json:"owner"`
	Severity         string     `json:"severity"`
	RotationLeadSec  int64      `json:"rotationLeadSec"`
	ExpiresAt        time.Time  `json:"expiresAt"`
	RotationDeadline time.Time  `json:"rotationDeadline"`
	RotatedAt        *time.Time `json:"rotatedAt,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
	OwnerToken       string     `json:"ownerToken,omitempty"`
}

func toKeyResponse(k *store.Key, token string) KeyResponse {
	lead := time.Duration(k.RotationLeadSec) * time.Second
	resp := KeyResponse{
		ID:               k.ID,
		Name:             k.Name,
		Owner:            k.Owner,
		Severity:         k.Severity,
		RotationLeadSec:  k.RotationLeadSec,
		ExpiresAt:        k.ExpiresAt,
		RotationDeadline: notify.RotationDeadline(k.ExpiresAt, lead),
		CreatedAt:        k.CreatedAt,
		OwnerToken:       token,
	}
	if k.RotatedAt.Valid {
		t := k.RotatedAt.Time
		resp.RotatedAt = &t
	}
	return resp
}

func (s *Server) createKey(w http.ResponseWriter, r *http.Request) {
	var req CreateKeyRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if req.Name == "" || req.Owner == "" || req.Secret == "" {
		writeError(w, http.StatusBadRequest, "name, owner and secret are required")
		return
	}
	if _, ok := notify.Tiers[req.Severity]; !ok {
		writeError(w, http.StatusBadRequest,
			"severity must be one of critical, high, standard, low")
		return
	}
	if req.RotationLeadSec < 0 {
		writeError(w, http.StatusBadRequest, "rotationLeadSec must be non-negative")
		return
	}
	expiresAt, err := time.Parse(time.RFC3339, req.ExpiresAt)
	if err != nil {
		writeError(w, http.StatusBadRequest, "expiresAt must be RFC3339, e.g. 2026-12-31T00:00:00Z")
		return
	}

	cipherText, err := s.cipher.Encrypt([]byte(req.Secret))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to encrypt secret")
		return
	}
	key := &store.Key{
		Name:            req.Name,
		Owner:           req.Owner,
		SecretCipher:    cipherText,
		Severity:        req.Severity,
		RotationLeadSec: req.RotationLeadSec,
		ExpiresAt:       expiresAt.UTC(),
	}
	id, err := s.store.CreateKey(key)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Generate the plan immediately so owners see scheduled reminders
	// without waiting for the next scheduler tick.
	if err := s.engine.Tick(r.Context()); err != nil {
		s.logger.Printf("initial schedule tick failed: %v", err)
	}

	token := secure.OwnerToken(s.masterKey, strconv.FormatInt(id, 10), key.Owner)
	writeJSON(w, http.StatusCreated, toKeyResponse(key, token))
}

func (s *Server) listKeys(w http.ResponseWriter, _ *http.Request) {
	keys, err := s.store.ListKeys()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]KeyResponse, 0, len(keys))
	for _, k := range keys {
		out = append(out, toKeyResponse(k, ""))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) getKey(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	k, err := s.store.GetKey(id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "key not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, toKeyResponse(k, ""))
}

func (s *Server) rotateKey(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	var req struct {
		NewSecret    string `json:"newSecret"`
		NewExpiresAt string `json:"newExpiresAt"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	_, err := s.store.GetKey(id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "key not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if req.NewSecret != "" {
		cipherText, err := s.cipher.Encrypt([]byte(req.NewSecret))
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to encrypt secret")
			return
		}
		if err := s.store.UpdateSecret(id, cipherText); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if req.NewExpiresAt != "" {
		expiresAt, err := time.Parse(time.RFC3339, req.NewExpiresAt)
		if err != nil {
			writeError(w, http.StatusBadRequest, "newExpiresAt must be RFC3339")
			return
		}
		if err := s.store.UpdateExpiry(id, expiresAt.UTC()); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if err := s.store.MarkRotated(id, time.Now().UTC()); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Re-arm monitoring by rebuilding the plan for the new expiry below;
	// the rotation timestamp is retained for audit.

	rotated, err := s.store.GetKey(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Re-plan reminders for the rotated key's new expiry.
	if err := s.engine.Tick(r.Context()); err != nil {
		s.logger.Printf("post-rotation tick failed: %v", err)
	}
	writeJSON(w, http.StatusOK, toKeyResponse(rotated, ""))
}

func parseID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid key id")
		return 0, false
	}
	return id, true
}

var _ = engine.ErrInvalidToken
