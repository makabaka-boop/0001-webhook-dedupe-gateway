package handler

import (
	"encoding/json"
	"net/http"

	"webhook-gateway/internal/metrics"
	"webhook-gateway/internal/service"
)

// Handler holds the service dependencies for HTTP request handling.
type Handler struct {
	events  *service.EventService
	replays *service.ReplayService
	sources *service.SourceService
	stats   *service.StatsService
	audit   *service.AuditService
	metrics *metrics.Registry
}

// New constructs a Handler with the given service dependencies.
func New(events *service.EventService, replays *service.ReplayService, sources *service.SourceService, stats *service.StatsService, audit *service.AuditService, m *metrics.Registry) *Handler {
	return &Handler{events: events, replays: replays, sources: sources, stats: stats, audit: audit, metrics: m}
}

func writeJSON(w http.ResponseWriter, code int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, errCode, message string) {
	writeJSON(w, code, map[string]string{
		"error":   errCode,
		"message": message,
	})
}
