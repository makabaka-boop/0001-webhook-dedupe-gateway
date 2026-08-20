package metrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCounterIncAndFormat(t *testing.T) {
	r := NewRegistry()
	r.Requests().Inc("payments", "validated")
	r.Requests().Inc("payments", "validated")
	r.Requests().Inc("alerts", "failed")
	r.Errors().Inc("invalid_signature")
	r.Replays().Inc("manual")
	r.ObserveLatency(25.5)

	rec := httptest.NewRecorder()
	r.Handler().ServeHTTP(rec, &http.Request{})
	body := rec.Body.String()

	for _, want := range []string{
		"webhook_requests_total",
		`source="payments",status="validated"} 2`,
		`source="alerts",status="failed"} 1`,
		"webhook_errors_total",
		`code="invalid_signature"} 1`,
		"webhook_replays_total",
		`trigger="manual"} 1`,
		"webhook_latency_ms_sum",
		"webhook_uptime_seconds",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics output missing %q", want)
		}
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
}

func TestEscapeLabel(t *testing.T) {
	if got := escapeLabel(`a"b\n`); got != `a\"b\\n` {
		t.Errorf("escapeLabel unexpected: %q", got)
	}
}
