package store

import (
	"database/sql"
	"strings"

	"webhook-gateway/internal/model"
)

// EventRepository provides data access for events.
type EventRepository struct{ db *sql.DB }

func NewEventRepository(db *sql.DB) *EventRepository { return &EventRepository{db: db} }

func scanEvent(row interface{ Scan(...interface{}) error }, errCode, errMsg *string) (*model.Event, error) {
	var e model.Event
	err := row.Scan(&e.ID, &e.SourceID, &e.SourceName, &e.EventID, &e.RawPayload,
		&e.NormalizedPayload, &e.Status, &e.ReceivedAt, &e.FirstDeliveryID,
		&e.DedupKey, &e.SignatureValid, errCode, errMsg)
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// GetByID returns an event by its primary key.
func (r *EventRepository) GetByID(id int64) (*model.Event, error) {
	row := r.db.QueryRow(`SELECT id, source_id, source_name, event_id, raw_payload,
		normalized_payload, status, received_at, first_delivery_id, dedup_key,
		signature_valid, error_code, error_message FROM events WHERE id = ?`, id)
	var errCode, errMsg string
	e, err := scanEvent(row, &errCode, &errMsg)
	if err != nil {
		return nil, err
	}
	e.ErrorCode = errCode
	e.ErrorMessage = errMsg
	return e, nil
}

// GetByDedupKey returns an event by its unique (source_name, event_id) key.
func (r *EventRepository) GetByDedupKey(key string) (*model.Event, error) {
	row := r.db.QueryRow(`SELECT id, source_id, source_name, event_id, raw_payload,
		normalized_payload, status, received_at, first_delivery_id, dedup_key,
		signature_valid, error_code, error_message FROM events WHERE dedup_key = ?`, key)
	var errCode, errMsg string
	e, err := scanEvent(row, &errCode, &errMsg)
	if err != nil {
		return nil, err
	}
	e.ErrorCode = errCode
	e.ErrorMessage = errMsg
	return e, nil
}

// Create inserts a new event and returns its assigned ID.
func (r *EventRepository) Create(e *model.Event) (int64, error) {
	res, err := r.db.Exec(`INSERT INTO events
		(source_id, source_name, event_id, raw_payload, normalized_payload, status,
		 received_at, first_delivery_id, dedup_key, signature_valid, error_code, error_message)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.SourceID, e.SourceName, e.EventID, e.RawPayload, e.NormalizedPayload, e.Status,
		e.ReceivedAt, e.FirstDeliveryID, e.DedupKey, e.SignatureValid, e.ErrorCode, e.ErrorMessage)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// SetFirstDeliveryID records the id of the first delivery attempt.
func (r *EventRepository) SetFirstDeliveryID(id, deliveryID int64) error {
	_, err := r.db.Exec(`UPDATE events SET first_delivery_id = ? WHERE id = ?`, deliveryID, id)
	return err
}

// UpdateToValidated marks a failed event as validated after successful replay.
func (r *EventRepository) UpdateToValidated(id int64, normalized string) error {
	_, err := r.db.Exec(`UPDATE events SET status=?, normalized_payload=?,
		signature_valid=1, error_code='', error_message='' WHERE id=?`,
		model.StatusValidated, normalized, id)
	return err
}

// List returns events with optional filtering and pagination.
func (r *EventRepository) List(source, status, from, to string, limit, offset int) ([]*model.Event, error) {
	q := `SELECT id, source_id, source_name, event_id, raw_payload,
		normalized_payload, status, received_at, first_delivery_id, dedup_key,
		signature_valid, error_code, error_message FROM events WHERE 1=1`
	var args []interface{}
	if source != "" {
		q += ` AND source_name = ?`
		args = append(args, source)
	}
	if status != "" {
		q += ` AND status = ?`
		args = append(args, status)
	}
	if from != "" {
		q += ` AND received_at >= ?`
		args = append(args, from)
	}
	if to != "" {
		q += ` AND received_at <= ?`
		args = append(args, to)
	}
	q += ` ORDER BY id DESC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)

	rows, err := r.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.Event
	var errCode, errMsg string
	for rows.Next() {
		e, err := scanEvent(rows, &errCode, &errMsg)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, e := range out {
		e.ErrorCode = errCode
		e.ErrorMessage = errMsg
	}
	return out, nil
}

// Count returns the number of events matching the filters.
func (r *EventRepository) Count(source, status, from, to string) (int64, error) {
	q := `SELECT COUNT(*) FROM events WHERE 1=1`
	var args []interface{}
	if source != "" {
		q += ` AND source_name = ?`
		args = append(args, source)
	}
	if status != "" {
		q += ` AND status = ?`
		args = append(args, status)
	}
	if from != "" {
		q += ` AND received_at >= ?`
		args = append(args, from)
	}
	if to != "" {
		q += ` AND received_at <= ?`
		args = append(args, to)
	}
	var n int64
	err := r.db.QueryRow(q, args...).Scan(&n)
	return n, err
}

// IsDupErr reports whether an error is a unique constraint violation.
func IsDupErr(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	return strings.Contains(s, "UNIQUE") || strings.Contains(s, "unique")
}
