package store

import (
	"database/sql"
	"strings"

	"webhook-gateway/internal/model"
)

// EventRepository provides data access for events.
type EventRepository struct{ db *sql.DB }

func NewEventRepository(db *sql.DB) *EventRepository { return &EventRepository{db: db} }

func scanEvent(row interface{ Scan(...interface{}) error }) (*model.Event, error) {
	var e model.Event
	err := row.Scan(&e.ID, &e.SourceID, &e.SourceName, &e.EventID, &e.RawPayload,
		&e.NormalizedPayload, &e.Status, &e.ReceivedAt, &e.FirstDeliveryID,
		&e.DedupKey, &e.SignatureValid, &e.ErrorCode, &e.ErrorMessage)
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
	return scanEvent(row)
}

// GetByDedupKey returns an event by its unique (source_name, event_id) key.
func (r *EventRepository) GetByDedupKey(key string) (*model.Event, error) {
	row := r.db.QueryRow(`SELECT id, source_id, source_name, event_id, raw_payload,
		normalized_payload, status, received_at, first_delivery_id, dedup_key,
		signature_valid, error_code, error_message FROM events WHERE dedup_key = ?`, key)
	return scanEvent(row)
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

// UpdateToValidated transitions a failed event to validated after a successful
// replay. The status='failed' guard makes the update conditional: an event that
// has already been validated (e.g. by a prior queue item) is left untouched.
// The returned bool reports whether a row was actually transitioned, so callers
// can distinguish a genuine replay from a no-op instead of treating the silent
// zero-row update as success.
func (r *EventRepository) UpdateToValidated(id int64, normalized string) (bool, error) {
	res, err := r.db.Exec(`UPDATE events SET status=?, normalized_payload=?,
		signature_valid=1, error_code='', error_message='' WHERE id=? AND status=?`,
		model.StatusValidated, normalized, id, model.StatusFailed)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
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
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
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
