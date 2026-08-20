package queue

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"webhook-gateway/internal/model"
	"webhook-gateway/internal/normalize"
	"webhook-gateway/internal/service"
	"webhook-gateway/internal/store"
	"webhook-gateway/internal/verify"
)

// TestFailedEventAutoReplayClearsSignatureInvalid reproduces the cross-layer
// stale-state chain: an invalid-signature payments webhook is persisted as
// failed and enqueued; the queue worker auto-replays it successfully. The
// event must become validated with a valid signature so that a subsequent
// manual replay is refused as not-replayable.
func TestFailedEventAutoReplayClearsSignatureInvalid(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	if err := store.NewSourceRepository(db.DB).SeedSource(); err != nil {
		t.Fatalf("seed source: %v", err)
	}

	svc := service.NewEventService(db, verify.New(), normalize.New())
	replaySvc := service.NewReplayService(db)

	raw := []byte(`{"event_id":"evt-bad-sig","type":"payment","amount":100}`)
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	res, err := svc.Ingest("payments", "deadbeef", ts, raw, "{}", time.Now())
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if res.Status != model.StatusFailed {
		t.Fatalf("expected failed ingest, got %s", res.Status)
	}

	events := store.NewEventRepository(db.DB)
	event, err := events.GetByDedupKey(res.DedupKey)
	if err != nil {
		t.Fatalf("load event: %v", err)
	}
	if event.SignatureValid {
		t.Fatalf("expected invalid signature stored as false")
	}

	queueRepo := store.NewQueueRepository(db.DB)
	item, err := queueRepo.GetByEventID(event.ID)
	if err != nil {
		t.Fatalf("load queue item: %v", err)
	}

	worker := NewWorker(db, normalize.New(), 1, 5, NewExponentialBackoff(time.Second, 2, 0))
	worker.process(item, time.Now())

	replayed, err := events.GetByID(event.ID)
	if err != nil {
		t.Fatalf("reload event: %v", err)
	}
	if replayed.Status != model.StatusValidated {
		t.Fatalf("expected validated after replay, got %s", replayed.Status)
	}
	if !replayed.SignatureValid {
		t.Fatalf("expected signature_valid=true after successful auto replay, got false (stale task-start state was written back)")
	}

	_, rerr := replaySvc.ManualReplay(event.ID)
	if !errors.Is(rerr, service.ErrNotReplayable) {
		t.Fatalf("expected ErrNotReplayable for validated event, got %v", rerr)
	}
}
