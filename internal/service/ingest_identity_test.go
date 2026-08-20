package service

import (
	"testing"
	"time"

	"webhook-gateway/internal/normalize"
)

// TestRawEventIDMatchesNormalizedEventID guarantees the dedup key and the
// normalized event identity resolve the SAME field when a payload carries both
// "id" and "event_id" with different values.
func TestRawEventIDMatchesNormalizedEventID(t *testing.T) {
	raw := []byte(`{"id":"evt-from-id","event_id":"evt-from-event-id","type":"payment"}`)

	n := normalize.New()
	normalized, err := n.Normalize("payments", raw)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}

	dedupID := RawEventID(raw)
	if dedupID != normalized.EventID {
		t.Fatalf("dedup key resolves identity to %q but normalized EventID is %q", dedupID, normalized.EventID)
	}
}

// TestIngestDedupUsesSameIdentityField verifies that two deliveries of the same
// event (same normalized identity) are recognized as duplicates rather than
// being re-persisted as new events.
func TestIngestDedupUsesSameIdentityField(t *testing.T) {
	s := newTestService(t)
	raw1 := []byte(`{"id":"event-1","event_id":"extra-a","type":"payment"}`)
	raw2 := []byte(`{"id":"event-1","event_id":"extra-b","type":"payment"}`)

	sig1, ts1 := signedHeaders("test-secret", raw1)
	if _, err := s.Ingest("payments", sig1, ts1, raw1, "{}", time.Now()); err != nil {
		t.Fatalf("first ingest: %v", err)
	}

	sig2, ts2 := signedHeaders("test-secret", raw2)
	res2, err := s.Ingest("payments", sig2, ts2, raw2, "{}", time.Now())
	if err != nil {
		t.Fatalf("second ingest: %v", err)
	}
	if res2.Status != "duplicate" {
		t.Fatalf("expected duplicate event, got status %q and event_id %q: same normalized identity was re-persisted", res2.Status, res2.EventID)
	}
}

// TestIngestDuplicateReturnsConsistentIdentity verifies that a detected
// duplicate reports back the same identity that was resolved for the request,
// and that the returned DedupKey matches the returned EventID.
func TestIngestDuplicateReturnsConsistentIdentity(t *testing.T) {
	s := newTestService(t)
	raw := []byte(`{"id":"evt-id-1","event_id":"evt-eid-1","type":"payment"}`)
	sig, ts := signedHeaders("test-secret", raw)
	now := time.Now()

	first, err := s.Ingest("payments", sig, ts, raw, "{}", now)
	if err != nil {
		t.Fatalf("first ingest: %v", err)
	}
	if first.DedupKey != "payments:"+first.EventID {
		t.Fatalf("dedup key %q does not match normalized event id %q", first.DedupKey, first.EventID)
	}

	second, err := s.Ingest("payments", sig, ts, raw, "{}", now)
	if err != nil {
		t.Fatalf("second ingest: %v", err)
	}
	if second.Status != "duplicate" {
		t.Fatalf("expected duplicate, got %q", second.Status)
	}
	if second.EventID != first.EventID {
		t.Fatalf("duplicate returned event id %q, want %q", second.EventID, first.EventID)
	}
	if second.DedupKey != "payments:"+second.EventID {
		t.Fatalf("duplicate dedup key %q does not match event id %q", second.DedupKey, second.EventID)
	}
}
