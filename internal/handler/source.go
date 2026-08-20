package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"webhook-gateway/internal/service"
)

// Sources handles GET /api/sources, POST /api/sources and
// PUT /api/sources/{id}, plus enable/disable and key rotation actions.
func (h *Handler) Sources(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/sources")
	path = strings.Trim(path, "/")

	if path == "" {
		switch r.Method {
		case http.MethodGet:
			h.listSources(w, r)
		case http.MethodPost:
			h.createSource(w, r)
		default:
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "GET or POST only")
		}
		return
	}

	parts := strings.Split(path, "/")
	id, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "source id must be an integer")
		return
	}

	if len(parts) == 2 && parts[1] == "rotate" {
		h.rotateKey(w, r, id)
		return
	}

	switch r.Method {
	case http.MethodGet:
		h.getSource(w, r, id)
	case http.MethodPut:
		h.updateSource(w, r, id)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "GET or PUT only")
	}
}

func (h *Handler) listSources(w http.ResponseWriter, _ *http.Request) {
	list, err := h.sources.List()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	for i := range list {
		list[i].Secret = ""
	}
	writeJSON(w, http.StatusOK, list)
}

func (h *Handler) getSource(w http.ResponseWriter, _ *http.Request, id int64) {
	s, err := h.sources.Get(id)
	if err != nil {
		if errors.Is(err, service.ErrSourceUpdateNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "source not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	s.Secret = ""
	writeJSON(w, http.StatusOK, s)
}

func (h *Handler) createSource(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name                      string   `json:"name"`
		Secret                    string   `json:"secret"`
		SignatureAlgorithm        string   `json:"signature_algorithm"`
		TimestampToleranceSeconds int      `json:"timestamp_tolerance_seconds"`
		RequiredFields            []string `json:"required_fields"`
		Enabled                   *bool    `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "invalid request body")
		return
	}
	if req.Name == "" || req.Secret == "" {
		writeError(w, http.StatusBadRequest, "missing_field", "name and secret are required")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	src, err := h.sources.Create(service.SourceInput{
		Name:                      req.Name,
		Secret:                    req.Secret,
		SignatureAlgorithm:        req.SignatureAlgorithm,
		TimestampToleranceSeconds: req.TimestampToleranceSeconds,
		RequiredFields:            req.RequiredFields,
		Enabled:                   enabled,
	})
	if err != nil {
		if errors.Is(err, service.ErrSourceAlreadyExists) {
			writeError(w, http.StatusConflict, "already_exists", "source name already exists")
			return
		}
		writeError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}
	src.Secret = ""
	writeJSON(w, http.StatusCreated, src)
}

func (h *Handler) updateSource(w http.ResponseWriter, r *http.Request, id int64) {
	var req struct {
		Name                      string   `json:"name"`
		Secret                    string   `json:"secret"`
		SignatureAlgorithm        string   `json:"signature_algorithm"`
		TimestampToleranceSeconds int      `json:"timestamp_tolerance_seconds"`
		RequiredFields            []string `json:"required_fields"`
		Enabled                   *bool    `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "invalid request body")
		return
	}
	input := service.SourceInput{
		Name:                      req.Name,
		Secret:                    req.Secret,
		SignatureAlgorithm:        req.SignatureAlgorithm,
		TimestampToleranceSeconds: req.TimestampToleranceSeconds,
		RequiredFields:            req.RequiredFields,
	}
	src, err := h.sources.Update(id, input)
	if err != nil {
		if errors.Is(err, service.ErrSourceUpdateNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "source not found")
			return
		}
		writeError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}
	if req.Enabled != nil {
		src, err = h.sources.Enable(id, *req.Enabled)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
			return
		}
	}
	src.Secret = ""
	writeJSON(w, http.StatusOK, src)
}

func (h *Handler) rotateKey(w http.ResponseWriter, r *http.Request, id int64) {
	if r.Method != http.MethodPost && r.Method != http.MethodPut {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST or PUT only")
		return
	}
	var req struct {
		Secret string `json:"secret"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "invalid request body")
		return
	}
	src, err := h.sources.RotateKey(id, req.Secret)
	if err != nil {
		if errors.Is(err, service.ErrSourceUpdateNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "source not found")
			return
		}
		writeError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, src)
}
