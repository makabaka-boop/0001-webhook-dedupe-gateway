package service

import (
	"time"

	"webhook-gateway/internal/model"
	"webhook-gateway/internal/store"
)

// StatsService exposes aggregate statistics for the dashboard.
type StatsService struct {
	metrics *store.MetricRepository
	events  *store.EventRepository
}

// NewStatsService constructs a StatsService.
func NewStatsService(db *store.Store) *StatsService {
	return &StatsService{
		metrics: store.NewMetricRepository(db.DB),
		events:  store.NewEventRepository(db.DB),
	}
}

// Overview returns the detailed dashboard projection at the current time.
func (s *StatsService) Overview(now time.Time) (*store.DetailedStats, error) {
	stats, err := s.metrics.Detailed(now)
	if err != nil {
		return nil, err
	}

	// Reconcile the validated/failed split for today by walking the event
	// listing and keying on the stored lifecycle status. The status is the
	// source of truth set by Ingest and flipped to validated by replay, so it
	// is not affected by whatever transient error_code a row happens to carry.
	events, err := s.events.List("", "", "", "", 100000, 0)
	if err != nil {
		return nil, err
	}

	day := now.Format("2006-01-02")
	var validated, failed int64
	for _, e := range events {
		if e.ReceivedAt.Format("2006-01-02") != day {
			continue
		}
		if e.Status == model.StatusFailed {
			failed++
		} else {
			validated++
		}
	}

	stats.TodayValidated = validated
	stats.TodayFailed = failed
	return stats, nil
}
