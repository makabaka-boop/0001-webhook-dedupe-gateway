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

// DeliveryCursor iterates delivery records returned by a query.
type DeliveryCursor struct {
	rows    *sql.Rows
	current *model.Delivery
	err     error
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

// Next advances the cursor and scans the next delivery.
func (c *DeliveryCursor) Next() bool {
	if c.err != nil || !c.rows.Next() {
		return false
	}
	delivery := &model.Delivery{}
	c.err = c.rows.Scan(
		&delivery.ID,
		&delivery.EventID,
		&delivery.AttemptNo,
		&delivery.Status,
		&delivery.RequestHeaders,
		&delivery.ResponseStatus,
		&delivery.ErrorMessage,
		&delivery.LatencyMS,
		&delivery.CreatedAt,
	)
	if c.err != nil {
		return false
	}
	c.current = delivery
	return true
}

// Value returns the delivery at the current cursor position.
func (c *DeliveryCursor) Value() *model.Delivery {
	return c.current
}

// Err returns the first scan or iteration error.
func (c *DeliveryCursor) Err() error {
	if c.err != nil {
		return c.err
	}
	return c.rows.Err()
}

// Close releases resources held by the cursor.
func (c *DeliveryCursor) Close() error {
	return c.rows.Close()
}
