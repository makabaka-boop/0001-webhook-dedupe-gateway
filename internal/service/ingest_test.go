package service

import (
	"strconv"
	"sync"
	"testing"
	"time"

	"webhook-gateway/internal/model"
	"webhook-gateway/internal/normalize"
	"webhook-gateway/internal/store"
	"webhook-gateway/internal/verify"
)

func newTestService(t *testing.T) *EventService {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	srcRepo := store.NewSourceRepository(db.DB)
	if err := srcRepo.SeedSource(); err != nil {
		t.Fatalf("seed source: %v", err)
	}
	return NewEventService(db, verify.New(), normalize.New())
}

func signedHeaders(secret string, raw []byte) (string, string) {
	v := verify.New()
	return v.Sign(secret, raw), strconv.FormatInt(time.Now().Unix(), 10)
}

func TestIngestValidEvent(t *testing.T) {
	s := newTestService(t)
	raw := []byte(`{"event_id":"evt-1","type":"payment","amount":100}`)
	sig, ts := signedHeaders("test-secret", raw)

	res, err := s.Ingest("payments", sig, ts, raw, "{}", time.Now())
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if res.Status != "validated" {
		t.Fatalf("expected validated, got %s", res.Status)
	}
	if res.EventID != "evt-1" {
		t.Fatalf("unexpected event id: %s", res.EventID)
	}
}

func TestIngestDuplicateReturnsFirst(t *testing.T) {
	s := newTestService(t)
	raw := []byte(`{"event_id":"evt-dup"}`)
	sig, ts := signedHeaders("test-secret", raw)
	now := time.Now()

	first, err := s.Ingest("payments", sig, ts, raw, "{}", now)
	if err != nil {
		t.Fatalf("first ingest: %v", err)
	}

	second, err := s.Ingest("payments", sig, ts, raw, "{}", now)
	if err != nil {
		t.Fatalf("second ingest: %v", err)
	}
	if second.Status != "duplicate" {
		t.Fatalf("expected duplicate, got %s", second.Status)
	}
	if second.ReplayOf != 1 {
		t.Fatalf("expected replay_of first event, got %d", second.ReplayOf)
	}
	_ = first
}

func TestIngestInvalidSignature(t *testing.T) {
	s := newTestService(t)
	raw := []byte(`{"event_id":"evt-bad"}`)
	_, ts := signedHeaders("test-secret", raw)

	res, err := s.Ingest("payments", "deadbeef", ts, raw, "{}", time.Now())
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if res.Status != "failed" {
		t.Fatalf("expected failed, got %s", res.Status)
	}
}

func TestIngestDeliveryStatusUsesSuccessFailed(t *testing.T) {
	s := newTestService(t)

	// Valid signature: delivery must record "success", never the event
	// lifecycle status "validated".
	rawValid := []byte(`{"event_id":"evt-del-ok","type":"payment"}`)
	sig, ts := signedHeaders("test-secret", rawValid)
	res, err := s.Ingest("payments", sig, ts, rawValid, "{}", time.Now())
	if err != nil {
		t.Fatalf("ingest valid: %v", err)
	}
	ev, err := s.events.GetByDedupKey(res.DedupKey)
	if err != nil {
		t.Fatalf("get valid event: %v", err)
	}
	detail, err := s.GetDetail(ev.ID)
	if err != nil {
		t.Fatalf("get valid detail: %v", err)
	}
	if len(detail.Deliveries) == 0 {
		t.Fatal("expected at least one delivery")
	}
	if got := detail.Deliveries[0].Status; got != model.DeliveryStatusSuccess {
		t.Fatalf("valid delivery status = %q, want %q", got, model.DeliveryStatusSuccess)
	}

	// Invalid signature: delivery must record "failed".
	rawBad := []byte(`{"event_id":"evt-del-bad","type":"payment"}`)
	_, tsBad := signedHeaders("test-secret", rawBad)
	resBad, err := s.Ingest("payments", "deadbeef", tsBad, rawBad, "{}", time.Now())
	if err != nil {
		t.Fatalf("ingest invalid: %v", err)
	}
	evBad, err := s.events.GetByDedupKey(resBad.DedupKey)
	if err != nil {
		t.Fatalf("get invalid event: %v", err)
	}
	detailBad, err := s.GetDetail(evBad.ID)
	if err != nil {
		t.Fatalf("get invalid detail: %v", err)
	}
	if len(detailBad.Deliveries) == 0 {
		t.Fatal("expected at least one delivery")
	}
	if got := detailBad.Deliveries[0].Status; got != model.DeliveryStatusFailed {
		t.Fatalf("invalid delivery status = %q, want %q", got, model.DeliveryStatusFailed)
	}
}

func TestIngestMissingRequiredFields(t *testing.T) {
	s := newTestService(t)
	// Create a source that requires a field named "account".
	audit := NewAuditService(s.db)
	srcSvc := NewSourceService(s.db, audit)
	strict, err := srcSvc.Create(SourceInput{Name: "strict", Secret: "secret", TimestampToleranceSeconds: 300})
	if err != nil {
		t.Fatalf("create source: %v", err)
	}
	if _, err := srcSvc.Update(strict.ID, SourceInput{RequiredFields: []string{"account"}}); err != nil {
		t.Fatalf("set required fields: %v", err)
	}
	raw := []byte(`{"event_id":"evt-nofield"}`)
	if _, err := s.Ingest("strict", "x", strconv.FormatInt(time.Now().Unix(), 10), raw, "{}", time.Now()); err == nil {
		t.Fatal("expected error for missing fields")
	}
}

func TestIngestConcurrentSameEventID(t *testing.T) {
	s := newTestService(t)
	raw := []byte(`{"event_id":"evt-conc"}`)
	sig, ts := signedHeaders("test-secret", raw)

	var wg sync.WaitGroup
	results := make([]*IngestResult, 20)
	errs := make([]error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx], errs[idx] = s.Ingest("payments", sig, ts, raw, "{}", time.Now())
		}(i)
	}
	wg.Wait()

	nonDup := 0
	for i := 0; i < 20; i++ {
		if errs[i] == nil && results[i].Status != "duplicate" {
			nonDup++
		}
	}
	if nonDup != 1 {
		t.Fatalf("expected exactly 1 non-duplicate event, got %d", nonDup)
	}
}
