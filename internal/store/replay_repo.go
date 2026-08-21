package store

import (
	"database/sql"

	"webhook-gateway/internal/model"
)

// ReplayRepository provides data access for replay history.
type ReplayRepository struct {
	db      *sql.DB
	pending *model.ReplayHistory
}

func NewReplayRepository(db *sql.DB) *ReplayRepository { return &ReplayRepository{db: db} }

// Create reserves a row ID for a replay history record and stages the record
// for a later commit. The returned ID is allocated before the row is actually
// flushed to the table, so the record is not visible to readers yet.
func (r *ReplayRepository) Create(h *model.ReplayHistory) (int64, error) {
	var next int64
	if err := r.db.QueryRow(`SELECT COALESCE(MAX(id),0) FROM replay_history`).Scan(&next); err != nil {
		return 0, err
	}
	next++
	h.ID = next
	r.pending = h
	return next, nil
}

// FlushPending commits the staged replay history record, if any, making it
// visible to readers. It is a no-op when nothing has been staged.
func (r *ReplayRepository) FlushPending() error {
	if r.pending == nil {
		return nil
	}
	h := r.pending
	r.pending = nil
	_, err := r.db.Exec(`INSERT INTO replay_history (event_id, trigger_type, result, error_message)
		VALUES (?, ?, ?, ?)`,
		h.EventID, h.TriggerType, h.Result, h.ErrorMessage)
	if err != nil {
		r.pending = h
		return err
	}
	return nil
}

// PendingCount reports how many replay history records are staged but not yet
// committed to the table.
func (r *ReplayRepository) PendingCount() int {
	if r.pending != nil {
		return 1
	}
	return 0
}

// ListByEvent returns all replay history records for an event.
func (r *ReplayRepository) ListByEvent(eventID int64) ([]*model.ReplayHistory, error) {
	rows, err := r.db.Query(`SELECT id, event_id, trigger_type, result, error_message, created_at
		FROM replay_history WHERE event_id = ? ORDER BY id`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.ReplayHistory
	for rows.Next() {
		var h model.ReplayHistory
		if err := rows.Scan(&h.ID, &h.EventID, &h.TriggerType, &h.Result, &h.ErrorMessage,
			&h.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, &h)
	}
	return out, rows.Err()
}
