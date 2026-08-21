package model

import "time"

// Event status constants describing the lifecycle state.
const (
	StatusValidated = "validated"
	StatusFailed    = "failed"
)

// IngestPayload carries the body representations used while accepting a
// webhook. Raw is the received body and Normalized is populated after the
// source-specific normalization step.
type IngestPayload struct {
	Raw        []byte
	Normalized []byte
}

// NewIngestPayload creates the payload passed through the webhook receive
// pipeline. Ownership of raw is transferred to the payload.
func NewIngestPayload(raw []byte) *IngestPayload {
	return &IngestPayload{Raw: raw}
}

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
