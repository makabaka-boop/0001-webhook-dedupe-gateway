package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRateLimiterAllow(t *testing.T) {
	l := NewRateLimiter(3, time.Minute)
	now := time.Now()
	for i := 0; i < 3; i++ {
		if !l.Allow("client-a", now) {
			t.Fatalf("request %d should be allowed", i+1)
		}
	}
	if l.Allow("client-a", now) {
		t.Fatal("4th request within window should be denied")
	}
	if !l.Allow("client-b", now) {
		t.Fatal("different client should have its own bucket")
	}
}

func TestRateLimiterWindowResets(t *testing.T) {
	l := NewRateLimiter(2, time.Minute)
	now := time.Now()
	l.Allow("c", now)
	l.Allow("c", now)
	if l.Allow("c", now) {
		t.Fatal("should be denied at limit")
	}
	// After the window elapses, the bucket resets.
	if !l.Allow("c", now.Add(2*time.Minute)) {
		t.Fatal("bucket should reset after window elapses")
	}
}

func TestRateLimiterHTTP(t *testing.T) {
	l := NewRateLimiter(1, time.Minute)
	var called int
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called++ })

	h := l.HTTP(next)
	for i := 0; i < 2; i++ {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		req.RemoteAddr = "1.2.3.4:1234"
		h.ServeHTTP(rec, req)
	}
	if called != 1 {
		t.Fatalf("expected 1 passthrough, got %d", called)
	}
}
