package queue

import (
	"testing"
	"time"

	"webhook-gateway/internal/model"
	"webhook-gateway/internal/normalize"
	"webhook-gateway/internal/store"
)

func TestWorkerNoSpuriousSuccessForAlreadyValidatedEvent(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	events := store.NewEventRepository(db.DB)
	queue := store.NewQueueRepository(db.DB)
	replays := store.NewReplayRepository(db.DB)

	// Simulate an event that has already been transitioned to validated by a
	// previous queue item, with a second pending queue item still pointing at it.
	eventID, err := events.Create(&model.Event{
		SourceID:          1,
		SourceName:        "payments",
		EventID:           "evt-x",
		RawPayload:        `{"event_id":"evt-x"}`,
		NormalizedPayload: `{"event_id":"evt-x"}`,
		Status:            model.StatusValidated,
		ReceivedAt:        time.Now(),
		DedupKey:          "payments:evt-x",
		SignatureValid:    true,
	})
	if err != nil {
		t.Fatalf("create event: %v", err)
	}
	if _, err := queue.Enqueue(eventID, time.Now().Add(-time.Second), 5); err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	w := NewWorker(db, normalize.New(), 1, 5, NewExponentialBackoff(time.Second, 2, time.Minute))
	w.runOnce()

	// The event was already validated, so this queue item must not be marked
	// succeeded, nor should a success replay history be recorded for a no-op.
	item, err := queue.GetByEventID(eventID)
	if err != nil {
		t.Fatalf("get queue item: %v", err)
	}
	if item.Status == model.QueueStatusSucceeded {
		t.Fatalf("queue item marked %q although event update was a no-op", model.QueueStatusSucceeded)
	}

	hist, err := replays.ListByEvent(eventID)
	if err != nil {
		t.Fatalf("list replay history: %v", err)
	}
	for _, h := range hist {
		if h.TriggerType == model.TriggerAuto && h.Result == model.ReplayResultSuccess {
			t.Fatalf("recorded success auto-replay although event was already validated")
		}
	}
}
