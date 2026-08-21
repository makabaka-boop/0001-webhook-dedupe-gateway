package queue

import (
	"testing"
	"time"

	"webhook-gateway/internal/model"
	"webhook-gateway/internal/normalize"
	"webhook-gateway/internal/store"
)

func newTestWorker(t *testing.T) (*Worker, *store.Store, *store.QueueRepository, *store.EventRepository, *store.ReplayRepository) {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	events := store.NewEventRepository(db.DB)
	queueRepo := store.NewQueueRepository(db.DB)
	replays := store.NewReplayRepository(db.DB)

	w := NewWorker(db, normalize.New(), 1, 5, NewExponentialBackoff(0, 2, 0))
	return w, db, queueRepo, events, replays
}

func seedFailedEvent(t *testing.T, events *store.EventRepository, queueRepo *store.QueueRepository, eventID string, now time.Time) *model.Event {
	t.Helper()
	raw := `{"event_id":"` + eventID + `","type":"payment","amount":100}`
	e := &model.Event{
		SourceID:          1,
		SourceName:        "payments",
		EventID:           eventID,
		RawPayload:        raw,
		NormalizedPayload: "",
		Status:            model.StatusFailed,
		ReceivedAt:        now,
		DedupKey:          "payments:" + eventID,
		SignatureValid:    false,
		ErrorCode:         "INVALID_SIGNATURE",
		ErrorMessage:      "invalid signature",
	}
	id, err := events.Create(e)
	if err != nil {
		t.Fatalf("create event %s: %v", eventID, err)
	}
	e.ID = id
	if _, err := queueRepo.Enqueue(id, now.Add(-time.Minute), 5); err != nil {
		t.Fatalf("enqueue event %s: %v", eventID, err)
	}
	return e
}

// A single failed event that succeeds on replay must have its auto-replay
// history committed and visible for the already-validated event without
// waiting for yet another run cycle.
func TestWorkerAutoReplayHistoryVisibleAfterIngestFailure(t *testing.T) {
	w, _, queueRepo, events, replays := newTestWorker(t)
	now := time.Now()
	ev := seedFailedEvent(t, events, queueRepo, "evt-1", now)

	w.runOnce()

	got, err := events.GetByID(ev.ID)
	if err != nil {
		t.Fatalf("get event: %v", err)
	}
	if got.Status != model.StatusValidated {
		t.Fatalf("event status = %q, want %q", got.Status, model.StatusValidated)
	}

	hist, err := replays.ListByEvent(ev.ID)
	if err != nil {
		t.Fatalf("list replay history: %v", err)
	}
	if len(hist) == 0 {
		t.Fatalf("event %d is validated but has no auto-replay history", ev.ID)
	}
	foundAuto := false
	for _, h := range hist {
		if h.EventID == ev.ID && h.TriggerType == model.TriggerAuto && h.Result == model.ReplayResultSuccess {
			foundAuto = true
		}
	}
	if !foundAuto {
		t.Fatalf("event %d missing auto replay history record", ev.ID)
	}
}

// Two failed events processed in the same run cycle must each keep their own
// auto-replay record; the later success must not overwrite the earlier one's
// staged history.
func TestWorkerAutoReplayDoesNotOverwritePendingHistory(t *testing.T) {
	w, _, queueRepo, events, replays := newTestWorker(t)
	now := time.Now()
	ev1 := seedFailedEvent(t, events, queueRepo, "evt-1", now)
	ev2 := seedFailedEvent(t, events, queueRepo, "evt-2", now)

	w.runOnce()

	for _, ev := range []*model.Event{ev1, ev2} {
		got, err := events.GetByID(ev.ID)
		if err != nil {
			t.Fatalf("get event %d: %v", ev.ID, err)
		}
		if got.Status != model.StatusValidated {
			t.Fatalf("event %d status = %q, want %q", ev.ID, got.Status, model.StatusValidated)
		}
	}

	hist1, err := replays.ListByEvent(ev1.ID)
	if err != nil {
		t.Fatalf("list replay history for evt-1: %v", err)
	}
	hist2, err := replays.ListByEvent(ev2.ID)
	if err != nil {
		t.Fatalf("list replay history for evt-2: %v", err)
	}
	if len(hist1) == 0 {
		t.Fatalf("event %d (evt-1) is validated but its auto-replay history was lost", ev1.ID)
	}
	if len(hist2) == 0 {
		t.Fatalf("event %d (evt-2) is validated but has no auto-replay history", ev2.ID)
	}
}
