package service

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"webhook-gateway/internal/model"
	"webhook-gateway/internal/store"
)

// Replay errors exposed to the HTTP layer.
var (
	ErrEventNotFound = errors.New("event not found")
	ErrNotReplayable = errors.New("event is not in failed state")
)

// ReplayService implements manual and automatic replay business logic.
type ReplayService struct {
	db      *store.Store
	events  *store.EventRepository
	replays *store.ReplayRepository
	queue   *store.QueueRepository
}

func NewReplayService(db *store.Store) *ReplayService {
	return &ReplayService{
		db:      db,
		events:  store.NewEventRepository(db.DB),
		replays: store.NewReplayRepository(db.DB),
		queue:   store.NewQueueRepository(db.DB),
	}
}

// ReplayResult is the response payload for a replay request.
type ReplayResult struct {
	ReplayID int64  `json:"replay_id"`
	Status   string `json:"status"`
}

// ManualReplay re-enqueues a failed/dead event and records the history.
func (s *ReplayService) ManualReplay(eventID int64) (*ReplayResult, error) {
	event, err := s.events.GetByID(eventID)
	if err == sql.ErrNoRows {
		return nil, ErrEventNotFound
	}
	if err != nil {
		return nil, err
	}
	if event.Status != model.StatusFailed {
		return nil, ErrNotReplayable
	}

	maxRetries := 5
	next := time.Now().Add(time.Second)
	item, ierr := s.queue.GetByEventID(eventID)
	switch {
	case ierr == nil:
		// The event already has a queue item from a prior failure (pending
		// retry or dead). failure_queue.event_id is unique, so reactivate the
		// existing item for an immediate manual retry instead of inserting a
		// duplicate row that would violate the unique constraint.
		if err := s.queue.Reschedule(item.ID, 0, next); err != nil {
			return nil, fmt.Errorf("reschedule: %w", err)
		}
	case errors.Is(ierr, sql.ErrNoRows):
		if _, err := s.queue.Enqueue(eventID, next, maxRetries); err != nil {
			return nil, fmt.Errorf("enqueue: %w", err)
		}
	default:
		return nil, ierr
	}

	h := &model.ReplayHistory{
		EventID:     eventID,
		TriggerType: model.TriggerManual,
		Result:      model.ReplayResultSuccess,
	}
	hid, err := s.replays.Create(h)
	if err != nil {
		return nil, err
	}

	return &ReplayResult{ReplayID: hid, Status: model.QueueStatusPending}, nil
}
