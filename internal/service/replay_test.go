package service

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"webhook-gateway/internal/model"
	"webhook-gateway/internal/normalize"
	"webhook-gateway/internal/store"
	"webhook-gateway/internal/verify"
)

func newReplayFixture(t *testing.T) (*EventService, *ReplayService) {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	if err := store.NewSourceRepository(db.DB).SeedSource(); err != nil {
		t.Fatalf("seed source: %v", err)
	}
	es := NewEventService(db, verify.New(), normalize.New())
	rs := NewReplayService(db)
	return es, rs
}

func TestInvalidSignatureEventIsManuallyReplayable(t *testing.T) {
	es, rs := newReplayFixture(t)

	// A well-formed webhook whose timestamp and required fields are valid but
	// whose signature is wrong.
	raw := []byte(`{"event_id":"evt-bad-sig","type":"payment","amount":100}`)
	ts := strconv.FormatInt(time.Now().Unix(), 10)

	res, err := es.Ingest("payments", "deadbeef", ts, raw, "{}", time.Now())
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if res.Status != model.StatusFailed {
		t.Fatalf("expected event status failed, got %q", res.Status)
	}

	ev, err := es.events.GetByDedupKey(res.DedupKey)
	if err != nil {
		t.Fatalf("load event: %v", err)
	}
	if ev.Status != model.StatusFailed {
		t.Fatalf("expected persisted status failed, got %q", ev.Status)
	}

	deliveries, err := es.deliveries.ListByEvent(ev.ID)
	if err != nil {
		t.Fatalf("list deliveries: %v", err)
	}
	if len(deliveries) == 0 {
		t.Fatal("expected at least one delivery")
	}
	if latest := deliveries[len(deliveries)-1]; latest.ResponseStatus != 401 {
		t.Fatalf("expected latest delivery response status 401, got %d", latest.ResponseStatus)
	}

	item, err := es.queue.GetByEventID(ev.ID)
	if err != nil {
		t.Fatalf("load queue item: %v", err)
	}
	if item.Status != model.QueueStatusPending {
		t.Fatalf("expected enqueued pending retry, got %q", item.Status)
	}

	// The event is failed and already enqueued for retry, so manual replay must
	// be allowed instead of being rejected because of the 401 delivery.
	rr, err := rs.ManualReplay(ev.ID)
	if errors.Is(err, ErrNotReplayable) {
		t.Fatalf("failed and enqueued event must be replayable, got ErrNotReplayable")
	}
	if err != nil {
		t.Fatalf("manual replay: %v", err)
	}
	if rr.Status != model.QueueStatusPending {
		t.Fatalf("expected pending replay status, got %q", rr.Status)
	}

	history, err := rs.replays.ListByEvent(ev.ID)
	if err != nil {
		t.Fatalf("list replay history: %v", err)
	}
	found := false
	for _, h := range history {
		if h.TriggerType == model.TriggerManual {
			found = true
		}
	}
	if !found {
		t.Fatal("expected a manual replay history record")
	}
}
