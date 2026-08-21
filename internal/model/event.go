package model

import "time"

// Event status constants describing the lifecycle state.
const (
	StatusValidated = "validated"
	StatusFailed    = "failed"
)

// WebhookInput carries an inbound request through the ingest pipeline.
type WebhookInput struct {
	SourceName string
	Signature  string
	Timestamp  string
	Raw        []byte
	Headers    string
	ReceivedAt time.Time
}

// NormalizedWebhook is the canonical shape produced for an inbound webhook.
type NormalizedWebhook struct {
	Raw       []byte                 `json:"-"`
	Version   string                 `json:"version"`
	Source    string                 `json:"source"`
	EventID   string                 `json:"event_id"`
	Type      string                 `json:"type"`
	Timestamp int64                  `json:"timestamp"`
	Data      map[string]interface{} `json:"data"`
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
