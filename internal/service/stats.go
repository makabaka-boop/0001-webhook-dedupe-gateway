package service

import (
	"time"

	"webhook-gateway/internal/store"
)

// StatsService exposes aggregate statistics for the dashboard.
type StatsService struct {
	metrics *store.MetricRepository
}

// NewStatsService constructs a StatsService.
func NewStatsService(db *store.Store) *StatsService {
	return &StatsService{metrics: store.NewMetricRepository(db.DB)}
}

// Overview returns the detailed dashboard projection at the current time.
func (s *StatsService) Overview(now time.Time) (*store.DetailedStats, error) {
	return s.metrics.Detailed(now)
}
