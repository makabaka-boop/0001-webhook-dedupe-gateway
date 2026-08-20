package model

import "time"

// Audit action constants recorded for configuration changes.
const (
	AuditActionSourceCreate    = "source.create"
	AuditActionSourceUpdate    = "source.update"
	AuditActionSourceDisable   = "source.disable"
	AuditActionSourceEnable    = "source.enable"
	AuditActionSourceKeyRotate = "source.rotate_key"
)

// AuditLog records a configuration change for change retention.
type AuditLog struct {
	ID        int64     `json:"id"`
	Action    string    `json:"action"`
	Entity    string    `json:"entity"`
	EntityID  int64     `json:"entity_id"`
	Actor     string    `json:"actor"`
	Before    string    `json:"before,omitempty"`
	After     string    `json:"after,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}
