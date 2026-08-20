package store

import (
	"database/sql"
	"time"

	"webhook-gateway/internal/model"
)

// QueueRepository provides data access for failure queue items.
type QueueRepository struct{ db *sql.DB }

func NewQueueRepository(db *sql.DB) *QueueRepository { return &QueueRepository{db: db} }

func scanQueueItem(row interface{ Scan(...interface{}) error }) (*model.FailureQueueItem, error) {
	var q model.FailureQueueItem
	err := row.Scan(&q.ID, &q.EventID, &q.NextRetryAt, &q.RetryCount, &q.MaxRetries, &q.Status)
	if err != nil {
		return nil, err
	}
	return &q, nil
}

// Enqueue inserts a new pending queue item for the event.
func (r *QueueRepository) Enqueue(eventID int64, nextRetry time.Time, maxRetries int) (int64, error) {
	res, err := r.db.Exec(`INSERT INTO failure_queue (event_id, next_retry_at, max_retries, status)
		VALUES (?, ?, ?, ?)`, eventID, nextRetry, maxRetries, model.QueueStatusPending)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// GetByEventID returns the queue item for the event, if any.
func (r *QueueRepository) GetByEventID(eventID int64) (*model.FailureQueueItem, error) {
	row := r.db.QueryRow(`SELECT id, event_id, next_retry_at, retry_count, max_retries, status
		FROM failure_queue WHERE event_id = ?`, eventID)
	return scanQueueItem(row)
}

// DueItems returns all pending items whose next retry time has passed.
func (r *QueueRepository) DueItems(now time.Time, limit int) ([]*model.FailureQueueItem, error) {
	rows, err := r.db.Query(`SELECT id, event_id, next_retry_at, retry_count, max_retries, status
		FROM failure_queue WHERE status = ? AND next_retry_at <= ?
		ORDER BY next_retry_at LIMIT ?`, model.QueueStatusPending, now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.FailureQueueItem
	for rows.Next() {
		q, err := scanQueueItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

// MarkSucceeded marks a queue item as successfully replayed.
func (r *QueueRepository) MarkSucceeded(id int64) error {
	var eventID int64
	if err := r.db.QueryRow(`SELECT event_id FROM failure_queue WHERE id=?`, id).Scan(&eventID); err != nil {
		return err
	}
	// Derive the closing status from the event's already-updated normalized
	// payload so the queue record mirrors the event's post-replay state.
	status := normalizedPayloadFor(eventID)
	_, err := r.db.Exec(`UPDATE failure_queue SET status=?, next_retry_at=CURRENT_TIMESTAMP
		WHERE id=?`, status, id)
	return err
}

// MarkDead marks a queue item as dead after exceeding max retries.
func (r *QueueRepository) MarkDead(id int64) error {
	_, err := r.db.Exec(`UPDATE failure_queue SET status=? WHERE id=?`, model.QueueStatusDead, id)
	return err
}

// Reschedule increments retry count and pushes next retry into the future.
func (r *QueueRepository) Reschedule(id int64, retryCount int, nextRetry time.Time) error {
	_, err := r.db.Exec(`UPDATE failure_queue SET retry_count=?, next_retry_at=?, status=?
		WHERE id=?`, retryCount, nextRetry, model.QueueStatusPending, id)
	return err
}
