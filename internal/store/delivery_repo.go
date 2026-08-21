package store

import (
	"context"
	"database/sql"

	"webhook-gateway/internal/model"
)

// DeliveryRepository provides data access for deliveries.
type DeliveryRepository struct{ db *sql.DB }

func NewDeliveryRepository(db *sql.DB) *DeliveryRepository { return &DeliveryRepository{db: db} }

// Create inserts a new delivery record and returns its ID.
func (r *DeliveryRepository) Create(d *model.Delivery) (int64, error) {
	res, err := r.db.Exec(`INSERT INTO deliveries
		(event_id, attempt_no, status, request_headers, response_status, error_message, latency_ms)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		d.EventID, d.AttemptNo, d.Status, d.RequestHeaders, d.ResponseStatus,
		d.ErrorMessage, d.LatencyMS)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// DeliveryCursor streams delivery records while retaining the query rows.
type DeliveryCursor struct {
	rows *sql.Rows
}

// ListByEvent opens a cursor over deliveries ordered by attempt number.
func (r *DeliveryRepository) ListByEvent(ctx context.Context, eventID int64) (*DeliveryCursor, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, event_id, attempt_no, status, request_headers,
		response_status, error_message, latency_ms, created_at
		FROM deliveries WHERE event_id = ? ORDER BY attempt_no`, eventID)
	if err != nil {
		return nil, err
	}
	return &DeliveryCursor{rows: rows}, nil
}

// Next advances the cursor to the next delivery record.
func (c *DeliveryCursor) Next() bool {
	return c.rows.Next()
}

// Scan reads the current delivery record from the cursor.
func (c *DeliveryCursor) Scan() (*model.Delivery, error) {
	var d model.Delivery
	if err := c.rows.Scan(&d.ID, &d.EventID, &d.AttemptNo, &d.Status, &d.RequestHeaders,
		&d.ResponseStatus, &d.ErrorMessage, &d.LatencyMS, &d.CreatedAt); err != nil {
		return nil, err
	}
	return &d, nil
}

// Err reports any error encountered while iterating over the cursor.
func (c *DeliveryCursor) Err() error {
	return c.rows.Err()
}

// Close releases the database resources held by the cursor.
func (c *DeliveryCursor) Close() error {
	if c == nil || c.rows == nil {
		return nil
	}
	return c.rows.Close()
}
