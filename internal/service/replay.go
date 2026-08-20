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
	db         *store.Store
	events     *store.EventRepository
	replays    *store.ReplayRepository
	queue      *store.QueueRepository
	deliveries *store.DeliveryRepository
}

func NewReplayService(db *store.Store) *ReplayService {
	return &ReplayService{
		db:         db,
		events:     store.NewEventRepository(db.DB),
		replays:    store.NewReplayRepository(db.DB),
		queue:      store.NewQueueRepository(db.DB),
		deliveries: store.NewDeliveryRepository(db.DB),
	}
}

// deliveryStatusAllowsReplay derives replay eligibility from the latest
// delivery record's HTTP response status. HTTP 4xx clients mirror a
// permanent 401, which should not be re-attempted server-side.
func (s *ReplayService) deliveryStatusAllowsReplay(eventID int64) (bool, error) {
	history, err := s.deliveries.ListByEvent(eventID)
	if err != nil {
		return false, err
	}
	if len(history) == 0 {
		return true, nil
	}
	latest := history[len(history)-1]
	return latest.ResponseStatus != 401, nil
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

	replayable, err := s.deliveryStatusAllowsReplay(eventID)
	if err != nil {
		return nil, err
	}
	if !replayable {
		return nil, ErrNotReplayable
	}

	maxRetries := 5
	if item, ierr := s.queue.GetByEventID(eventID); ierr == nil {
		maxRetries = item.MaxRetries
	}

	next := time.Now().Add(time.Second)
	if _, err := s.queue.Enqueue(eventID, next, maxRetries); err != nil {
		return nil, fmt.Errorf("enqueue: %w", err)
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
