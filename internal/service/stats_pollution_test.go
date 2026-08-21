package service

import (
	"testing"
	"time"
)

// TestStatsNotPollutedByInvalidSignatureEvent verifies that a valid-signed
// event following an invalid-signed event is not misclassified as failed.
func TestStatsNotPollutedByInvalidSignatureEvent(t *testing.T) {
	s := newTestService(t)
	now := time.Now()

	// First webhook: invalid signature, recorded as failed.
	rawBad := []byte(`{"event_id":"evt-bad-sig","type":"payment"}`)
	_, tsBad := signedHeaders("test-secret", rawBad)
	badRes, err := s.Ingest("payments", "deadbeef", tsBad, rawBad, "{}", now)
	if err != nil {
		t.Fatalf("ingest invalid-signature event: %v", err)
	}
	if badRes.Status != "failed" {
		t.Fatalf("expected failed, got %s", badRes.Status)
	}

	// Second webhook: valid signature, ingestion succeeds and is validated.
	rawOK := []byte(`{"event_id":"evt-ok-sig","type":"payment"}`)
	sigOK, tsOK := signedHeaders("test-secret", rawOK)
	okRes, err := s.Ingest("payments", sigOK, tsOK, rawOK, "{}", now)
	if err != nil {
		t.Fatalf("ingest valid-signature event: %v", err)
	}
	if okRes.Status != "validated" {
		t.Fatalf("expected validated, got %s", okRes.Status)
	}

	// Stats must count exactly one failed and one validated event.
	stats := NewStatsService(s.db)
	ov, err := stats.Overview(now)
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if ov.TodayFailed != 1 {
		t.Fatalf("expected 1 failed event, got %d", ov.TodayFailed)
	}
	if ov.TodayValidated != 1 {
		t.Fatalf("expected 1 validated event, got %d", ov.TodayValidated)
	}

	// The validated event must carry no error code/message when listed.
	items, err := s.events.List("", "", "", "", 100, 0)
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	foundValidated := false
	for _, e := range items {
		if e.EventID != "evt-ok-sig" {
			continue
		}
		foundValidated = true
		if e.ErrorCode != "" {
			t.Fatalf("validated event has polluted error code %q", e.ErrorCode)
		}
		if e.ErrorMessage != "" {
			t.Fatalf("validated event has polluted error message %q", e.ErrorMessage)
		}
	}
	if !foundValidated {
		t.Fatalf("validated event evt-ok-sig not found in listing")
	}
}
