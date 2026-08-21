package queue

import (
	"encoding/json"
	"log"
	"time"

	"webhook-gateway/internal/model"
	"webhook-gateway/internal/normalize"
	"webhook-gateway/internal/store"
)

// Worker periodically drains the failure queue and retries failed events with
// exponential backoff until they succeed or exceed max retries.
type Worker struct {
	queue      *store.QueueRepository
	events     *store.EventRepository
	replays    *store.ReplayRepository
	normalizer *normalize.Normalizer
	interval   time.Duration
	maxRetries int
	backoff    BackoffStrategy
	stop       chan struct{}
	done       chan struct{}
	logger     *log.Logger

	// replayHistoryBuf holds the most recently staged auto-replay record
	// until it is flushed at the start of the next run cycle.
	replayHistoryBuf *model.ReplayHistory
}

func NewWorker(db *store.Store, n *normalize.Normalizer, intervalSec, maxRetries int, backoff BackoffStrategy) *Worker {
	if backoff == nil {
		backoff = NewExponentialBackoff(time.Second, 2, 5*time.Minute)
	}
	return &Worker{
		queue:      store.NewQueueRepository(db.DB),
		events:     store.NewEventRepository(db.DB),
		replays:    store.NewReplayRepository(db.DB),
		normalizer: n,
		interval:   time.Duration(intervalSec) * time.Second,
		maxRetries: maxRetries,
		backoff:    backoff,
		stop:       make(chan struct{}),
		done:       make(chan struct{}),
		logger:     log.New(log.Writer(), "queue-worker ", log.LstdFlags),
	}
}

// Start launches the worker loop in a background goroutine.
func (w *Worker) Start() { go w.loop() }

// Stop signals the worker to terminate and waits for it to finish.
func (w *Worker) Stop() {
	close(w.stop)
	<-w.done
}

func (w *Worker) loop() {
	defer close(w.done)
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()
	for {
		select {
		case <-w.stop:
			return
		case <-ticker.C:
			w.runOnce()
		}
	}
}

func (w *Worker) runOnce() {
	if err := w.flushReplayHistory(); err != nil {
		w.logger.Printf("flush replay history: %v", err)
	}
	now := time.Now()
	items, err := w.queue.DueItems(now, 10)
	if err != nil {
		w.logger.Printf("load due items: %v", err)
		return
	}
	for _, item := range items {
		w.process(item, now)
	}
}

func (w *Worker) flushReplayHistory() error {
	if err := w.replays.FlushPending(); err != nil {
		return err
	}
	w.replayHistoryBuf = nil
	return nil
}

// process re-validates a failed event's stored raw payload. On success the
// event is transitioned to validated, replay history is recorded and the queue
// item is closed; on failure exponential backoff is applied until dead.
func (w *Worker) process(item *model.FailureQueueItem, now time.Time) {
	event, err := w.events.GetByID(item.EventID)
	if err != nil {
		w.logger.Printf("load event %d: %v", item.EventID, err)
		return
	}

	normalized, err := w.normalizer.Normalize(event.SourceName, []byte(event.RawPayload))
	if err != nil {
		w.fail(item, now, "normalize failed")
		return
	}
	normJSON, err := json.Marshal(normalized)
	if err != nil {
		w.fail(item, now, "marshal failed")
		return
	}

	if err := w.events.UpdateToValidated(event.ID, string(normJSON)); err != nil {
		w.logger.Printf("update event %d: %v", item.EventID, err)
		return
	}
	if err := w.queue.MarkSucceeded(item.ID); err != nil {
		w.logger.Printf("mark succeeded %d: %v", item.ID, err)
		return
	}
	replay := &model.ReplayHistory{
		EventID:     event.ID,
		TriggerType: model.TriggerAuto,
		Result:      model.ReplayResultSuccess,
	}
	if _, err := w.replays.Create(replay); err != nil {
		w.logger.Printf("record replay history %d: %v", event.ID, err)
		return
	}
	w.replayHistoryBuf = replay
	w.logger.Printf("event %d auto-replayed successfully", event.ID)
}

func (w *Worker) fail(item *model.FailureQueueItem, now time.Time, msg string) {
	nextCount := item.RetryCount + 1
	max := item.MaxRetries
	if max <= 0 {
		max = w.maxRetries
	}
	if nextCount >= max {
		if err := w.queue.MarkDead(item.ID); err != nil {
			w.logger.Printf("mark dead %d: %v", item.ID, err)
			return
		}
		w.logger.Printf("event %d exhausted retries, marked dead", item.EventID)
		return
	}
	backoff := w.backoff.Delay(nextCount)
	next := now.Add(backoff)
	if err := w.queue.Reschedule(item.ID, nextCount, next); err != nil {
		w.logger.Printf("reschedule %d: %v", item.ID, err)
		return
	}
	w.logger.Printf("event %d retry %d scheduled in %s (%s)", item.EventID, nextCount, backoff, msg)
}
