package main

import (
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"webhook-gateway/internal/config"
	"webhook-gateway/internal/httpserver"
	"webhook-gateway/internal/metrics"
	"webhook-gateway/internal/normalize"
	"webhook-gateway/internal/queue"
	"webhook-gateway/internal/service"
	"webhook-gateway/internal/store"
	"webhook-gateway/internal/verify"
)

func main() {
	cfg := config.Load()
	logger := log.New(os.Stdout, "webhook-gateway ", log.LstdFlags)

	db, err := store.Open(cfg.DBPath)
	if err != nil {
		logger.Fatalf("open db: %v", err)
	}
	defer db.Close()

	verifier := verify.New()
	normalizer := normalize.New()

	sourceRepo := store.NewSourceRepository(db.DB)
	if err := sourceRepo.SeedSource(); err != nil {
		logger.Fatalf("seed default source: %v", err)
	}

	audit := service.NewAuditService(db)

	eventService := service.NewEventService(db, verifier, normalizer)
	replayService := service.NewReplayService(db)
	sourceService := service.NewSourceService(db, audit)
	statsService := service.NewStatsService(db)
	metricRegistry := metrics.NewRegistry()

	// Configurable backoff strategy: base BackoffBaseSec, exponential factor 2,
	// capped at BackoffMaxSec.
	backoff := queue.NewExponentialBackoff(
		time.Duration(cfg.BackoffBaseSec)*time.Second,
		2,
		time.Duration(cfg.BackoffMaxSec)*time.Second,
	)

	worker := queue.NewWorker(db, normalizer, cfg.RetryInterval, cfg.MaxRetries, backoff)
	worker.Start()

	limiter := httpserver.NewLimiter(cfg.RateLimit, cfg.RateLimitWindowSec)
	router := httpserver.NewRouter(httpserver.RouterConfig{
		Events:  eventService,
		Replays: replayService,
		Sources: sourceService,
		Stats:   statsService,
		Audit:   audit,
		Metrics: metricRegistry,
		Limiter: limiter,
	})

	srv := &http.Server{
		Addr:    ":" + cfg.Port,
		Handler: router,
	}

	go func() {
		logger.Printf("listening on :%s", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Fatalf("server: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	httpserver.Shutdown(logger, srv, worker.Stop, 10*time.Second)
}
