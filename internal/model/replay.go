package model

import "time"

// Replay trigger types.
const (
	TriggerAuto   = "auto"
	TriggerManual = "manual"
)

// Replay result constants.
const (
	ReplayResultSuccess = "success"
)

// ReplayHistory records one replay attempt of a failed event.
type ReplayHistory struct {
	ID           int64     `json:"id"`
	EventID      int64     `json:"event_id"`
	TriggerType  string    `json:"trigger_type"`
	Result       string    `json:"result"`
	ErrorMessage string    `json:"error_message"`
	CreatedAt    time.Time `json:"created_at"`
}
