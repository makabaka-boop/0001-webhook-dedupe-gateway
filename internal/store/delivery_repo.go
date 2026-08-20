package store

import (
	"database/sql"

	"webhook-gateway/internal/model"
)

// DeliveryRepository provides data access for deliveries.
type DeliveryRepository struct{ db *sql.DB }

func NewDeliveryRepository(db *sql.DB) *DeliveryRepository { return &DeliveryRepository{db: db} }

// Create inserts a new delivery record and returns its ID.
func (r *DeliveryRepository) Create(d *model.Delivery) (int64, error) {
	status := deriveResponseStatus(d)
	res, err := r.db.Exec(`INSERT INTO deliveries
		(event_id, attempt_no, status, request_headers, response_status, error_message, latency_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		d.EventID, d.AttemptNo, d.Status, d.RequestHeaders, status,
		d.ErrorMessage, d.LatencyMS)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// deriveResponseStatus maps a delivery outcome onto the HTTP response status
// recorded for that attempt. A failed delivery is always recorded with an
// unauthorized status so downstream retry logic can distinguish it from a
// transient error.
func deriveResponseStatus(d *model.Delivery) int {
	if d.ResponseStatus != 0 {
		return d.ResponseStatus
	}
	switch d.Status {
	case model.DeliveryStatusFailed:
		return httpStatusUnauthorized
	case model.DeliveryStatusSuccess:
		return httpStatusOK
	default:
		return d.ResponseStatus
	}
}

const (
	httpStatusOK           = 200
	httpStatusUnauthorized = 401
)

// ListByEvent returns all deliveries for an event ordered by attempt number.
func (r *DeliveryRepository) ListByEvent(eventID int64) ([]*model.Delivery, error) {
	rows, err := r.db.Query(`SELECT id, event_id, attempt_no, status, request_headers,
		response_status, error_message, latency_ms, created_at
		FROM deliveries WHERE event_id = ? ORDER BY attempt_no`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.Delivery
	for rows.Next() {
		var d model.Delivery
		if err := rows.Scan(&d.ID, &d.EventID, &d.AttemptNo, &d.Status, &d.RequestHeaders,
			&d.ResponseStatus, &d.ErrorMessage, &d.LatencyMS, &d.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, &d)
	}
	return out, rows.Err()
}
