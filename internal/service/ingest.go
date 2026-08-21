package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"webhook-gateway/internal/model"
	"webhook-gateway/internal/normalize"
	"webhook-gateway/internal/store"
	"webhook-gateway/internal/verify"
)

// Ingest errors exposed to the HTTP layer for status mapping.
var (
	ErrSourceNotFound   = errors.New("source not found")
	ErrSourceDisabled   = errors.New("source disabled")
	ErrInvalidJSON      = errors.New("invalid json body")
	ErrMissingField     = errors.New("missing required fields")
	ErrInvalidSignature = errors.New("invalid signature")
	ErrTimestampRange   = errors.New("timestamp out of tolerance")
	ErrInvalidTimestamp = errors.New("invalid timestamp")
)

// EventService implements the ingest and query business logic.
type EventService struct {
	db         *store.Store
	sources    *store.SourceRepository
	events     *store.EventRepository
	deliveries *store.DeliveryRepository
	replays    *store.ReplayRepository
	queue      *store.QueueRepository
	verifier   *verify.Verifier
	normalizer *normalize.Normalizer
}

func NewEventService(db *store.Store, v *verify.Verifier, n *normalize.Normalizer) *EventService {
	return &EventService{
		db:         db,
		sources:    store.NewSourceRepository(db.DB),
		events:     store.NewEventRepository(db.DB),
		deliveries: store.NewDeliveryRepository(db.DB),
		replays:    store.NewReplayRepository(db.DB),
		queue:      store.NewQueueRepository(db.DB),
		verifier:   v,
		normalizer: n,
	}
}

// IngestResult is the response payload for a webhook delivery.
type IngestResult struct {
	EventID  string `json:"event_id"`
	DedupKey string `json:"dedup_key"`
	Status   string `json:"status"`
	ReplayOf int64  `json:"replay_of,omitempty"`
}

// Ingest processes an inbound webhook: validates signature, timestamp and
// required fields, normalizes the payload and idempotently persists the event.
func (s *EventService) Ingest(sourceName string, signature, timestamp string, raw []byte, headers string, now time.Time) (*IngestResult, error) {
	src, err := s.sources.GetByName(sourceName)
	if err == sql.ErrNoRows {
		return nil, ErrSourceNotFound
	}
	if err != nil {
		return nil, err
	}
	if !src.Enabled {
		return nil, ErrSourceDisabled
	}

	var data map[string]interface{}
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, ErrInvalidJSON
	}

	required, err := s.sources.ParseRequiredFields(src.RequiredFields)
	if err != nil {
		return nil, err
	}
	if missing := s.normalizer.CheckRequiredFields(data, required); len(missing) > 0 {
		return nil, fmt.Errorf("%w: %v", ErrMissingField, missing)
	}

	valid, err := s.verifier.VerifyTimestamp(timestamp, src.TimestampToleranceSeconds, now)
	if err != nil {
		return nil, ErrInvalidTimestamp
	}
	if !valid {
		return nil, ErrTimestampRange
	}

	normalized, err := s.normalizer.Normalize(sourceName, raw)
	if err != nil {
		return nil, ErrInvalidJSON
	}

	sigValid := s.verifier.VerifyWithAlgorithm(src.SignatureAlgorithm, src.Secret, signature, raw)
	normJSON, _ := json.Marshal(normalized)
	dedupKey := DedupKey(sourceName, normalized.EventID)

	event := &model.Event{
		SourceID:          src.ID,
		SourceName:        sourceName,
		EventID:           normalized.EventID,
		RawPayload:        string(raw),
		NormalizedPayload: string(normJSON),
		Status:            model.StatusValidated,
		ReceivedAt:        now,
		DedupKey:          dedupKey,
		SignatureValid:    sigValid,
	}
	if !sigValid {
		event.Status = model.StatusFailed
		event.ErrorCode = "INVALID_SIGNATURE"
		event.ErrorMessage = ErrInvalidSignature.Error()
	}

	id, err := s.events.Create(event)
	if err != nil {
		if store.IsDupErr(err) {
			existing, gerr := s.events.GetByDedupKey(dedupKey)
			if gerr != nil {
				return nil, gerr
			}
			return DuplicateResult(existing), nil
		}
		return nil, err
	}
	event.ID = id

	latency := time.Since(now).Milliseconds()
	delivery := &model.Delivery{
		EventID:        id,
		AttemptNo:      1,
		RequestHeaders: headers,
		LatencyMS:      latency,
	}
	if sigValid {
		delivery.Status = model.DeliveryStatusSuccess
		delivery.ResponseStatus = 200
	} else {
		delivery.Status = model.DeliveryStatusFailed
		delivery.ResponseStatus = 401
		delivery.ErrorMessage = ErrInvalidSignature.Error()
	}
	did, derr := s.deliveries.Create(delivery)
	if derr != nil {
		return nil, derr
	}
	_ = s.events.SetFirstDeliveryID(id, did)

	if !sigValid {
		if err := s.enqueueFailed(event.ID, 1, now); err != nil {
			return nil, err
		}
	}

	result := &IngestResult{
		EventID:  event.EventID,
		DedupKey: event.DedupKey,
		Status:   event.Status,
	}
	return result, nil
}

func (s *EventService) enqueueFailed(eventID int64, maxRetries int, now time.Time) error {
	next := now.Add(time.Duration(1<<0) * time.Second)
	_, err := s.queue.Enqueue(eventID, next, maxRetries)
	return err
}

// EventDetail is the full event response including deliveries and replays.
type EventDetail struct {
	*model.Event
	Deliveries []*model.Delivery      `json:"deliveries"`
	Replays    []*model.ReplayHistory `json:"replay_history"`
}

// GetDetail returns an event plus its deliveries and replay history.
func (s *EventService) GetDetail(ctx context.Context, id int64) (*EventDetail, error) {
	event, err := s.events.GetByID(id)
	if err != nil {
		return nil, err
	}
	// The SQLite connection pool allows only a single open connection
	// (SetMaxOpenConns(1)), and an open cursor holds it until Close. The
	// delivery cursor must therefore be fully consumed and closed before the
	// replay cursor is opened; otherwise the replay query blocks waiting for
	// the connection the delivery cursor still holds, timing out the request
	// context (or blocking indefinitely with no deadline) and leaving both
	// deliveries and replay_history unreturned.
	deliveryCursor, err := s.deliveries.ListByEvent(ctx, id)
	if err != nil {
		return nil, err
	}
	var deliveries []*model.Delivery
	for deliveryCursor.Next() {
		deliveries = append(deliveries, deliveryCursor.Value())
	}
	dErr := deliveryCursor.Err()
	if cerr := deliveryCursor.Close(); dErr == nil {
		dErr = cerr
	}
	if dErr != nil {
		return nil, dErr
	}

	replayCursor, err := s.replays.ListByEvent(ctx, id)
	if err != nil {
		return nil, err
	}
	defer replayCursor.Close()

	var replays []*model.ReplayHistory
	for replayCursor.Next() {
		replays = append(replays, replayCursor.Value())
	}
	if err := replayCursor.Err(); err != nil {
		return nil, err
	}

	return &EventDetail{Event: event, Deliveries: deliveries, Replays: replays}, nil
}

// ListEvents returns a page of events plus the total count.
func (s *EventService) ListEvents(source, status, from, to string, page, size int) ([]*model.Event, int64, error) {
	total, err := s.events.Count(source, status, from, to)
	if err != nil {
		return nil, 0, err
	}
	offset := (page - 1) * size
	items, err := s.events.List(source, status, from, to, size, offset)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}
