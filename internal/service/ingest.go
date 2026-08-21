package service

import (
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

// Ingest is the compatibility entry point for callers that pass a body slice.
// The caller retains ownership of raw, so the receive pipeline works on a copy.
func (s *EventService) Ingest(sourceName string, signature, timestamp string, raw []byte, headers string, now time.Time) (*IngestResult, error) {
	body := append([]byte(nil), raw...)
	payload := model.NewIngestPayload(body)
	return s.IngestPayload(sourceName, signature, timestamp, payload, headers, now)
}

// IngestPayload processes an inbound webhook: validates its source, required
// fields, timestamp and signature, then normalizes and persists the event.
func (s *EventService) IngestPayload(sourceName string, signature, timestamp string, payload *model.IngestPayload, headers string, now time.Time) (*IngestResult, error) {
	if payload == nil {
		return nil, ErrInvalidJSON
	}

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
	if err := json.Unmarshal(payload.Raw, &data); err != nil {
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

	sigValid := s.verifier.VerifyWithAlgorithm(
		src.SignatureAlgorithm,
		src.Secret,
		signature,
		payload.Raw,
	)

	normalized, err := s.normalizer.NormalizePayload(sourceName, payload)
	if err != nil {
		return nil, ErrInvalidJSON
	}

	dedupKey := DedupKey(sourceName, normalized.EventID)

	event := &model.Event{
		SourceID:          src.ID,
		SourceName:        sourceName,
		EventID:           normalized.EventID,
		RawPayload:        string(payload.Raw),
		NormalizedPayload: string(payload.Normalized),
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
func (s *EventService) GetDetail(id int64) (*EventDetail, error) {
	event, err := s.events.GetByID(id)
	if err != nil {
		return nil, err
	}
	deliveries, err := s.deliveries.ListByEvent(id)
	if err != nil {
		return nil, err
	}
	replays, err := s.replays.ListByEvent(id)
	if err != nil {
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
