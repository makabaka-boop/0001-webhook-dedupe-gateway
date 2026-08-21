package store

import (
	"database/sql"

	"webhook-gateway/internal/model"
)

// ReplayRepository provides data access for replay history.
type ReplayRepository struct {
	db *sql.DB
}

func NewReplayRepository(db *sql.DB) *ReplayRepository { return &ReplayRepository{db: db} }

// Create persists a replay history record immediately and returns the assigned
// row ID. Because the row is committed synchronously, it is visible to every
// reader — including other ReplayRepository instances backed by the same
// database — as soon as Create returns. There is no staged buffer to be
// overwritten by a later Create or to linger uncommitted across run cycles,
// which is what previously caused auto-replay history to go missing.
func (r *ReplayRepository) Create(h *model.ReplayHistory) (int64, error) {
	res, err := r.db.Exec(`INSERT INTO replay_history (event_id, trigger_type, result, error_message)
		VALUES (?, ?, ?, ?)`,
		h.EventID, h.TriggerType, h.Result, h.ErrorMessage)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	h.ID = id
	return id, nil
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
