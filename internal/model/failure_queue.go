package model

import "time"

// Failure queue status constants.
const (
	QueueStatusPending   = "pending"
	QueueStatusSucceeded = "succeeded"
	QueueStatusDead      = "dead"
)

// FailureQueueItem tracks automatic retry progress of a failed event.
type FailureQueueItem struct {
	ID          int64     `json:"id"`
	EventID     int64     `json:"event_id"`
	NextRetryAt time.Time `json:"next_retry_at"`
	RetryCount  int       `json:"retry_count"`
	MaxRetries  int       `json:"max_retries"`
	Status      string    `json:"status"`
}
