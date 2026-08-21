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
	normalized, _, err := n.NormalizeInto(source, raw, nil)
	if err != nil {
		return nil, err
	}

	return normalized, nil
}

// NormalizeInto parses raw JSON and appends its canonical representation to
// dst. The returned byte slice includes any existing prefix in dst.
func (n *Normalizer) NormalizeInto(source string, raw, dst []byte) (*Normalized, []byte, error) {
	var data map[string]interface{}
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, dst, err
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
		return nil, dst, err
	}

	dst = append(dst, encoded...)
	return normalized, dst, nil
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
