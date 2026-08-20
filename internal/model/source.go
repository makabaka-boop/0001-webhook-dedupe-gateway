package model

import "time"

// Source is a configured webhook ingress point identified by its unique name.
type Source struct {
	ID                        int64     `json:"id"`
	Name                      string    `json:"name"`
	Secret                    string    `json:"secret,omitempty"`
	SignatureAlgorithm        string    `json:"signature_algorithm"`
	TimestampToleranceSeconds int       `json:"timestamp_tolerance_seconds"`
	RequiredFields            string    `json:"required_fields"`
	Enabled                   bool      `json:"enabled"`
	CreatedAt                 time.Time `json:"created_at"`
	UpdatedAt                 time.Time `json:"updated_at"`
}

const DefaultSignatureAlgorithm = "HMAC-SHA256"
const DefaultTimestampTolerance = 300
