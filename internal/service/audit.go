package service

import (
	"encoding/json"
	"time"

	"webhook-gateway/internal/model"
	"webhook-gateway/internal/store"
)

// AuditService records and reads configuration change audit logs.
type AuditService struct {
	audit *store.AuditRepository
}

// NewAuditService constructs an AuditService.
func NewAuditService(db *store.Store) *AuditService {
	return &AuditService{audit: store.NewAuditRepository(db.DB)}
}

// Record persists a single audit entry, encoding any structured before/after
// snapshots as JSON strings for retention.
func (s *AuditService) Record(action, entity string, entityID int64, actor string, before, after interface{}) error {
	bJSON := encodeSnapshot(before)
	aJSON := encodeSnapshot(after)
	_, err := s.audit.Create(&model.AuditLog{
		Action:   action,
		Entity:   entity,
		EntityID: entityID,
		Actor:    actor,
		Before:   bJSON,
		After:    aJSON,
	})
	return err
}

// List returns audit entries for an entity with pagination, newest first.
func (s *AuditService) List(entity string, page, size int) ([]*model.AuditLog, int64, error) {
	total, err := s.audit.Count(entity)
	if err != nil {
		return nil, 0, err
	}
	offset := (page - 1) * size
	items, err := s.audit.List(entity, size, offset)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// RetainBefore prunes audit entries older than the cutoff timestamp and
// returns the number of rows removed.
func (s *AuditService) RetainBefore(cutoff time.Time) (int64, error) {
	return s.audit.DeleteBefore(cutoff)
}

func encodeSnapshot(v interface{}) string {
	if v == nil {
		return ""
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}
