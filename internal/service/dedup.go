package service

import (
	"encoding/json"

	"webhook-gateway/internal/model"
)

// DedupKey computes the stable idempotency key used to detect duplicate
// deliveries for the same (source, event_id) pair.
func DedupKey(sourceName, eventID string) string {
	return sourceName + ":" + eventID
}

// RawEventID extracts the primary event id used for idempotency directly from
// a raw JSON payload, preferring the "id" field and falling back to "event_id".
// The precedence must mirror Normalizer.Normalize so the dedup key and the
// persisted EventID resolve to the same identity field for a given payload.
func RawEventID(raw []byte) string {
	var m map[string]interface{}
	if err := json.Unmarshal(raw, &m); err != nil {
		return ""
	}
	if id, _ := m["id"].(string); id != "" {
		return id
	}
	id, _ := m["event_id"].(string)
	return id
}

// DuplicateResult builds the response returned when a duplicate delivery is
// detected, referencing the first persisted event.
func DuplicateResult(existing *model.Event) *IngestResult {
	return &IngestResult{
		EventID:  existing.EventID,
		DedupKey: existing.DedupKey,
		Status:   "duplicate",
		ReplayOf: existing.ID,
	}
}
