package store

import (
	"database/sql"
	"time"

	"webhook-gateway/internal/model"
)

// AuditRepository provides data access for configuration change audit logs.
type AuditRepository struct{ db *sql.DB }

// NewAuditRepository constructs an AuditRepository.
func NewAuditRepository(db *sql.DB) *AuditRepository { return &AuditRepository{db: db} }

const auditColumns = `id, action, entity, entity_id, actor, before, after, created_at`

func scanAudit(row interface{ Scan(...interface{}) error }) (*model.AuditLog, error) {
	var a model.AuditLog
	if err := row.Scan(&a.ID, &a.Action, &a.Entity, &a.EntityID, &a.Actor,
		&a.Before, &a.After, &a.CreatedAt); err != nil {
		return nil, err
	}
	return &a, nil
}

// Create inserts a new audit log entry and returns its ID.
func (r *AuditRepository) Create(a *model.AuditLog) (int64, error) {
	res, err := r.db.Exec(`INSERT INTO audit_logs
		(action, entity, entity_id, actor, before, after)
		VALUES (?, ?, ?, ?, ?, ?)`,
		a.Action, a.Entity, a.EntityID, a.Actor, a.Before, a.After)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// List returns audit entries filtered by entity, newest first, paginated.
func (r *AuditRepository) List(entity string, limit, offset int) ([]*model.AuditLog, error) {
	q := `SELECT ` + auditColumns + ` FROM audit_logs WHERE 1=1`
	var args []interface{}
	if entity != "" {
		q += ` AND entity = ?`
		args = append(args, entity)
	}
	q += ` ORDER BY id DESC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)

	rows, err := r.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.AuditLog
	for rows.Next() {
		a, err := scanAudit(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// Count returns the number of audit entries matching the entity filter.
func (r *AuditRepository) Count(entity string) (int64, error) {
	q := `SELECT COUNT(*) FROM audit_logs WHERE 1=1`
	var args []interface{}
	if entity != "" {
		q += ` AND entity = ?`
		args = append(args, entity)
	}
	var n int64
	if err := r.db.QueryRow(q, args...).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// DeleteBefore removes audit entries older than the cutoff time (retention).
func (r *AuditRepository) DeleteBefore(cutoff time.Time) (int64, error) {
	res, err := r.db.Exec(`DELETE FROM audit_logs WHERE created_at < ?`, cutoff)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
