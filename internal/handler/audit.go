package handler

import (
	"net/http"
	"strconv"
	"time"
)

// Audit handles GET /api/audit (list) and DELETE /api/audit (retention prune).
func (h *Handler) Audit(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.listAudit(w, r)
	case http.MethodDelete:
		h.pruneAudit(w, r)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "GET or DELETE only")
	}
}

func (h *Handler) listAudit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	entity := q.Get("entity")
	page, _ := strconv.Atoi(q.Get("page"))
	size, _ := strconv.Atoi(q.Get("size"))
	if page <= 0 {
		page = 1
	}
	if size <= 0 || size > 100 {
		size = 20
	}
	items, total, err := h.audit.List(entity, page, size)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"items": items,
		"total": total,
		"page":  page,
		"size":  size,
	})
}

func (h *Handler) pruneAudit(w http.ResponseWriter, r *http.Request) {
	beforeStr := r.URL.Query().Get("before")
	beforeUnix, err := strconv.ParseInt(beforeStr, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "before must be a unix timestamp")
		return
	}
	removed, err := h.audit.RetainBefore(time.Unix(beforeUnix, 0))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"removed": removed})
}
