package normalize

import "encoding/json"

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
func (n *Normalizer) Normalize(source string, raw []byte) (*Normalized, error) {
	var data map[string]interface{}
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, err
	}

	eventID, _ := data["id"].(string)
	if eventID == "" {
		eventID, _ = data["event_id"].(string)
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

	return &Normalized{
		Version:   "1.0",
		Source:    source,
		EventID:   eventID,
		Type:      eventType,
		Timestamp: ts,
		Data:      data,
	}, nil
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
