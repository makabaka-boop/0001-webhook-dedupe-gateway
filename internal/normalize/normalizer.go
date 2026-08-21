package normalize

import (
	"encoding/json"
	"errors"

	"webhook-gateway/internal/model"
)

var errNilPayload = errors.New("nil ingest payload")

// Normalizer converts a raw JSON payload into a normalized structure with a
// stable event_id, timestamp and type, preserving the original body values.
type Normalizer struct{}

func New() *Normalizer { return &Normalizer{} }

// Normalized is the canonical event shape delivered to downstream consumers.
type Normalized struct {
	Version   string                 `json:"version"`
	Source    string                 `json:"source"`
	EventID   string                 `json:"event_id"`
	Type      string                 `json:"type"`
	Timestamp int64                  `json:"timestamp"`
	Data      map[string]interface{} `json:"data"`
}

// Normalize parses raw JSON, extracts the event_id and common metadata fields.
// It remains available to callers that do not need the encoded canonical body.
func (n *Normalizer) Normalize(source string, raw []byte) (*Normalized, error) {
	payload := model.NewIngestPayload(raw)
	return n.NormalizePayload(source, payload)
}

// NormalizePayload parses the received body and stores the encoded canonical
// representation alongside it for the remainder of the receive pipeline.
func (n *Normalizer) NormalizePayload(source string, payload *model.IngestPayload) (*Normalized, error) {
	var data map[string]interface{}
	if payload == nil {
		return nil, errNilPayload
	}
	if err := json.Unmarshal(payload.Raw, &data); err != nil {
		return nil, err
	}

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

	normalized := &Normalized{
		Version:   "1.0",
		Source:    source,
		EventID:   eventID,
		Type:      eventType,
		Timestamp: ts,
		Data:      data,
	}

	encoded, err := json.Marshal(normalized)
	if err != nil {
		return nil, err
	}
	payload.Raw = reserve(payload.Raw, len(encoded))
	payload.Normalized = append(payload.Raw[:0], encoded...)

	return normalized, nil
}

// reserve grows body storage once so the receive path can reuse it while
// producing the canonical representation.
func reserve(raw []byte, size int) []byte {
	if cap(raw) >= size {
		return raw
	}

	grown := make([]byte, len(raw), size)
	copy(grown, raw)
	return grown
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
