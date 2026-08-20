package store

import (
	"database/sql"
	"time"

	"webhook-gateway/internal/model"
)

// MetricRepository provides aggregate queries feeding the statistics dashboard
// and Prometheus instrumentation beyond the basic today count.
type MetricRepository struct{ db *sql.DB }

// NewMetricRepository constructs a MetricRepository.
func NewMetricRepository(db *sql.DB) *MetricRepository { return &MetricRepository{db: db} }

// DetailedStats is the full dashboard projection returned by the stats API.
type DetailedStats struct {
	TotalEvents       int64 `json:"total_events"`
	TodayTotal        int64 `json:"today_total"`
	TodayValidated    int64 `json:"today_validated"`
	TodayFailed       int64 `json:"today_failed"`
	PendingRetries    int64 `json:"pending_retries"`
	DeadLetters       int64 `json:"dead_letters"`
	Deliveries        int64 `json:"deliveries"`
	Sources           int64 `json:"sources"`
	AvgLatencyMS      int64 `json:"avg_latency_ms"`
	ReplayAutoCount   int64 `json:"replay_auto_count"`
	ReplayManualCount int64 `json:"replay_manual_count"`
}

// Detailed builds the aggregate stats for the dashboard. It counts all-time
// events, today's split, queue backlog, delivery throughput and replay mix.
func (r *MetricRepository) Detailed(now time.Time) (*DetailedStats, error) {
	s := &DetailedStats{}
	day := now.Format("2006-01-02")

	queries := []struct {
		q string
		d *int64
	}{
		{`SELECT COUNT(*) FROM events`, &s.TotalEvents},
		{`SELECT COUNT(*) FROM events WHERE date(received_at) = ?`, &s.TodayTotal},
		{`SELECT COUNT(*) FROM events WHERE date(received_at) = ? AND status = ?`, &s.TodayValidated},
		{`SELECT COUNT(*) FROM events WHERE date(received_at) = ? AND status = ?`, &s.TodayFailed},
		{`SELECT COUNT(*) FROM failure_queue WHERE status = ?`, &s.PendingRetries},
		{`SELECT COUNT(*) FROM failure_queue WHERE status = ?`, &s.DeadLetters},
		{`SELECT COUNT(*) FROM deliveries`, &s.Deliveries},
		{`SELECT COUNT(*) FROM sources`, &s.Sources},
		{`SELECT COALESCE(AVG(latency_ms), 0) FROM deliveries`, &s.AvgLatencyMS},
		{`SELECT COUNT(*) FROM replay_history WHERE trigger_type = ?`, &s.ReplayAutoCount},
		{`SELECT COUNT(*) FROM replay_history WHERE trigger_type = ?`, &s.ReplayManualCount},
	}
	args := [][]interface{}{
		nil,
		{day},
		{day, model.StatusValidated},
		{day, model.StatusFailed},
		{model.QueueStatusPending},
		{model.QueueStatusDead},
		nil,
		nil,
		nil,
		{model.TriggerAuto},
		{model.TriggerManual},
	}
	for i, q := range queries {
		if err := r.db.QueryRow(q.q, args[i]...).Scan(q.d); err != nil {
			return nil, err
		}
	}
	return s, nil
}
