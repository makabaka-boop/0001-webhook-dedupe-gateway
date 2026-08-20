package queue

import (
	"strconv"
	"testing"
	"time"

	"webhook-gateway/internal/model"
	"webhook-gateway/internal/normalize"
	"webhook-gateway/internal/service"
	"webhook-gateway/internal/store"
	"webhook-gateway/internal/verify"
)

// TestAutoRetryMarksQueueSucceeded reproduces the invalid-signature delivery
// path end to end: ingest a signed-invalid webhook so it lands in failure_queue
// as pending, then drive one worker pass. The retry must normalize the stored
// raw payload, transition the event to validated, and close the queue item by
// writing status=succeeded. The regression asserts the queue row is no longer
// pending and is actually succeeded (not silently cleared to an empty string
// that leaves DueItems blind to it).
func TestAutoRetryMarksQueueSucceeded(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	if err := store.NewSourceRepository(db.DB).SeedSource(); err != nil {
		t.Fatalf("seed source: %v", err)
	}

	svc := service.NewEventService(db, verify.New(), normalize.New())
	raw := []byte(`{"event_id":"evt-auto-retry","type":"payment","amount":50}`)
	ts := strconv.FormatInt(time.Now().Unix(), 10)

	// Signature is intentionally wrong so the event is stored as failed and
	// enqueued for automatic retry.
	res, err := svc.Ingest("payments", "deadbeef", ts, raw, "{}", time.Now())
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if res.Status != model.StatusFailed {
		t.Fatalf("expected initially failed, got %s", res.Status)
	}

	queueRepo := store.NewQueueRepository(db.DB)
	eventRepo := store.NewEventRepository(db.DB)

	created, err := eventRepo.GetByDedupKey(res.DedupKey)
	if err != nil {
		t.Fatalf("load created event: %v", err)
	}
	eventID := created.ID

	item, err := queueRepo.GetByEventID(eventID)
	if err != nil {
		t.Fatalf("load queue item: %v", err)
	}
	if item.Status != model.QueueStatusPending {
		t.Fatalf("queue item should start pending, got %s", item.Status)
	}

	// Force the pending item due now and run a single worker pass.
	now := time.Now()
	if err := queueRepo.Reschedule(item.ID, 0, now.Add(-time.Second)); err != nil {
		t.Fatalf("make due: %v", err)
	}

	w := NewWorker(db, normalize.New(), 1, 3, NewExponentialBackoff(time.Second, 2, 0))
	w.runOnce()

	event, err := eventRepo.GetByID(eventID)
	if err != nil {
		t.Fatalf("reload event: %v", err)
	}
	if event.Status != model.StatusValidated {
		t.Fatalf("expected event validated after retry, got %s", event.Status)
	}
	if !event.SignatureValid {
		t.Fatalf("expected signature_valid=true after retry, got false")
	}

	after, err := queueRepo.GetByEventID(eventID)
	if err != nil {
		t.Fatalf("reload queue item: %v", err)
	}
	if after.Status != model.QueueStatusSucceeded {
		t.Fatalf("failure_queue status = %q, want %q", after.Status, model.QueueStatusSucceeded)
	}

	// The now-succeeded item must no longer surface as a due pending item.
	due, err := queueRepo.DueItems(time.Now().Add(time.Hour), 10)
	if err != nil {
		t.Fatalf("due items: %v", err)
	}
	for _, q := range due {
		if q.ID == item.ID {
			t.Fatalf("succeeded queue item %d still returned as due", item.ID)
		}
	}
}
