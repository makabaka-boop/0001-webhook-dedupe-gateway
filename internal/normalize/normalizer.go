package normalize

import (
	"encoding/json"

	"webhook-gateway/internal/model"
)

// Normalizer converts a raw JSON payload into a normalized structure with a
// stable event_id, timestamp and type, preserving the original body values.
type Normalizer struct{}

func New() *Normalizer { return &Normalizer{} }

// Normalized remains available to callers that use the standalone normalizer.
type Normalized = model.NormalizedWebhook

// Normalize parses raw JSON, extracts the event_id and common metadata fields.
func (n *Normalizer) Normalize(source string, raw []byte) (*Normalized, error) {
	var data map[string]interface{}
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, err
	}
	return normalizedWebhook(source, raw, data), nil
}

// NormalizeWebhook parses a request for the ingest pipeline. The original raw
// bytes are preserved verbatim in the result: signature verification and the
// persisted raw_payload must operate on exactly the bytes the client sent, so
// no compaction or rewriting is performed. json.Unmarshal tolerates the
// insignificant whitespace the client may include.
func (n *Normalizer) NormalizeWebhook(input *model.WebhookInput) (*model.NormalizedWebhook, error) {
	var data map[string]interface{}
	if err := json.Unmarshal(input.Raw, &data); err != nil {
		return nil, err
	}
	return normalizedWebhook(input.SourceName, input.Raw, data), nil
}

func normalizedWebhook(source string, raw []byte, data map[string]interface{}) *model.NormalizedWebhook {
	eventID, _ := data["event_id"].(string)
	if eventID == "" {
		eventID, _ = data["id"].(string)
	}

	eventType, _ := data["type"].(string)
	if eventType == "" {
		eventType, _ = data["event_type"].(string)
		if eventType == "" {
			eventType = "webhook"
		}
	}

	var ts int64
	if f, ok := data["timestamp"].(float64); ok {
		ts = int64(f)
	}

	return &model.NormalizedWebhook{
		Raw:       raw,
		Version:   "1.0",
		Source:    source,
		EventID:   eventID,
		Type:      eventType,
		Timestamp: ts,
		Data:      data,
	}
}

// CheckRequiredFields reports whether all required keys exist in the payload.
func (n *Normalizer) CheckRequiredFields(data map[string]interface{}, required []string) []string {
	var missing []string
	for _, key := range required {
		if _, ok := data[key]; !ok {
			missing = append(missing, key)
		}
	}
	return missing
}
