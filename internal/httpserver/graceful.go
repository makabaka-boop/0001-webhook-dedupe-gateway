package httpserver

import (
	"context"
	"log"
	"net/http"
	"time"
)

// Shutdown gracefully drains the HTTP server within a timeout and stops the
// background worker before returning. It centralizes the orderly exit sequence
// used by the main entrypoint.
func Shutdown(logger *log.Logger, srv *http.Server, stopWorker func(), timeout time.Duration) {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	stopWorker()
	if err := srv.Shutdown(ctx); err != nil {
		logger.Printf("shutdown error: %v", err)
	} else {
		logger.Println("shutdown complete")
	}
}
