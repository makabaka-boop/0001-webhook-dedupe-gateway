package model

import "time"

// Delivery status constants.
const (
	DeliveryStatusSuccess = "success"
	DeliveryStatusFailed  = "failed"
)

// Delivery records a single delivery attempt of an event.
type Delivery struct {
	ID             int64     `json:"id"`
	EventID        int64     `json:"event_id"`
	AttemptNo      int       `json:"attempt_no"`
	Status         string    `json:"status"`
	RequestHeaders string    `json:"request_headers"`
	ResponseStatus int       `json:"response_status"`
	ErrorMessage   string    `json:"error_message"`
	LatencyMS      int64     `json:"latency_ms"`
	CreatedAt      time.Time `json:"created_at"`
}
