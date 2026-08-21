package store

import (
	"context"
	"database/sql"

	"webhook-gateway/internal/model"
)

// ReplayRepository provides data access for replay history.
type ReplayRepository struct{ db *sql.DB }

func NewReplayRepository(db *sql.DB) *ReplayRepository { return &ReplayRepository{db: db} }

// Create inserts a replay history record and returns its ID.
func (r *ReplayRepository) Create(h *model.ReplayHistory) (int64, error) {
	res, err := r.db.Exec(`INSERT INTO replay_history (event_id, trigger_type, result, error_message)
		VALUES (?, ?, ?, ?)`,
		h.EventID, h.TriggerType, h.Result, h.ErrorMessage)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ReplayCursor iterates replay history records returned by a query.
type ReplayCursor struct {
	rows    *sql.Rows
	current *model.ReplayHistory
	err     error
}

// ListByEvent opens a cursor over replay history records for an event.
func (r *ReplayRepository) ListByEvent(ctx context.Context, eventID int64) (*ReplayCursor, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, event_id, trigger_type, result, error_message, created_at
		FROM replay_history WHERE event_id = ? ORDER BY id`, eventID)
	if err != nil {
		return nil, err
	}
	return &ReplayCursor{rows: rows}, nil
}

// Next advances the cursor and scans the next replay record.
func (c *ReplayCursor) Next() bool {
	if c.err != nil || !c.rows.Next() {
		return false
	}
	history := &model.ReplayHistory{}
	c.err = c.rows.Scan(
		&history.ID,
		&history.EventID,
		&history.TriggerType,
		&history.Result,
		&history.ErrorMessage,
		&history.CreatedAt,
	)
	if c.err != nil {
		return false
	}
	c.current = history
	return true
}

// Value returns the replay record at the current cursor position.
func (c *ReplayCursor) Value() *model.ReplayHistory {
	return c.current
}

// Err returns the first scan or iteration error.
func (c *ReplayCursor) Err() error {
	if c.err != nil {
		return c.err
	}
	return c.rows.Err()
}

// Close releases resources held by the cursor.
func (c *ReplayCursor) Close() error {
	return c.rows.Close()
}
