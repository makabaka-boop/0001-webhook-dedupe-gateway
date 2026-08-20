package service

import "webhook-gateway/internal/model"

// DedupKey computes the stable idempotency key used to detect duplicate
// deliveries for the same (source, event_id) pair.
func DedupKey(sourceName, eventID string) string {
	return sourceName + ":" + eventID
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
