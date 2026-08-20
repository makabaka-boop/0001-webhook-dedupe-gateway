package httpserver

import (
	"net/http"
	"time"

	"webhook-gateway/internal/handler"
	"webhook-gateway/internal/metrics"
	"webhook-gateway/internal/middleware"
	"webhook-gateway/internal/service"
)

// RouterConfig carries all dependencies required to assemble the HTTP routes.
type RouterConfig struct {
	Events  *service.EventService
	Replays *service.ReplayService
	Sources *service.SourceService
	Stats   *service.StatsService
	Audit   *service.AuditService
	Metrics *metrics.Registry
	Limiter *middleware.RateLimiter
}

// NewRouter assembles the HTTP routes and middleware chain.
func NewRouter(cfg RouterConfig) http.Handler {
	h := handler.New(cfg.Events, cfg.Replays, cfg.Sources, cfg.Stats, cfg.Audit, cfg.Metrics)

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", h.Health)
	mux.Handle("/metrics", cfg.Metrics.Handler())
	mux.HandleFunc("/webhooks/", h.Webhook)
	mux.HandleFunc("/api/events", h.Event)
	mux.HandleFunc("/api/events/", h.Event)
	mux.HandleFunc("/api/sources", h.Sources)
	mux.HandleFunc("/api/sources/", h.Sources)
	mux.HandleFunc("/api/stats", h.Stats)
	mux.HandleFunc("/api/audit", h.Audit)
	mux.Handle("/", http.FileServer(http.Dir("web")))

	var wrapped http.Handler = mux
	if cfg.Limiter != nil {
		wrapped = cfg.Limiter.HTTP(wrapped)
	}
	return Logging(wrapped)
}

// NewLimiter returns a fixed-window rate limiter suitable for the webhook
// ingest endpoint defaults, configurable via limit and window length.
func NewLimiter(limit, windowSec int) *middleware.RateLimiter {
	return middleware.NewRateLimiter(limit, time.Duration(windowSec)*time.Second)
}
