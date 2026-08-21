package model

import "time"

// Event status constants describing the lifecycle state.
const (
	StatusValidated = "validated"
	StatusFailed    = "failed"
)

// Event is a normalized inbound webhook payload.
type Event struct {
	ID                int64     `json:"id"`
	SourceID          int64     `json:"source_id"`
	SourceName        string    `json:"source_name"`
	EventID           string    `json:"event_id"`
	RawPayload        string    `json:"raw_payload"`
	NormalizedPayload string    `json:"normalized_payload"`
	Status            string    `json:"status"`
	ReceivedAt        time.Time `json:"received_at"`
	FirstDeliveryID   int64     `json:"first_delivery_id"`
	DedupKey          string    `json:"dedup_key"`
	SignatureValid    bool      `json:"signature_valid"`
	ErrorCode         string    `json:"error_code"`
	ErrorMessage      string    `json:"error_message"`
}

// EventPayload owns the serialized payload values stored with an event.
type EventPayload struct {
	RawPayload        string
	NormalizedPayload string
}

// NewEventPayload materializes raw and normalized bytes after normalization
// has completed.
func NewEventPayload(raw, normalized []byte) EventPayload {
	return EventPayload{
		RawPayload:        string(raw),
		NormalizedPayload: string(normalized),
	}
}
