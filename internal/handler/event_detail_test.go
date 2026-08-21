package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"webhook-gateway/internal/httpserver"
	"webhook-gateway/internal/metrics"
	"webhook-gateway/internal/model"
	"webhook-gateway/internal/normalize"
	"webhook-gateway/internal/service"
	"webhook-gateway/internal/store"
	"webhook-gateway/internal/verify"
)

func newDetailTestHandler(t *testing.T) (http.Handler, *store.Store) {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.NewSourceRepository(db.DB).SeedSource(); err != nil {
		t.Fatalf("seed source: %v", err)
	}
	audit := service.NewAuditService(db)
	return httpserver.NewRouter(httpserver.RouterConfig{
		Events:  service.NewEventService(db, verify.New(), normalize.New()),
		Replays: service.NewReplayService(db),
		Sources: service.NewSourceService(db, audit),
		Stats:   service.NewStatsService(db),
		Audit:   audit,
		Metrics: metrics.NewRegistry(),
	}), db
}

func TestEventDetailDeadlineReturnsCompleteDeliveriesAndReplayHistory(t *testing.T) {
	h, db := newDetailTestHandler(t)
	raw := []byte(`{"event_id":"evt-detail-lifecycle","type":"payment"}`)
	signature := verify.New().Sign("test-secret", raw)
	webhook := httptest.NewRequest(http.MethodPost, "/webhooks/payments", bytes.NewReader(raw))
	webhook.Header.Set("X-Signature", signature)
	webhook.Header.Set("X-Timestamp", strconv.FormatInt(time.Now().Unix(), 10))
	webhookRec := httptest.NewRecorder()
	h.ServeHTTP(webhookRec, webhook)
	if webhookRec.Code != http.StatusOK {
		t.Fatalf("webhook: expected 200, got %d: %s", webhookRec.Code, webhookRec.Body.String())
	}

	event, err := store.NewEventRepository(db.DB).GetByDedupKey(service.DedupKey("payments", "evt-detail-lifecycle"))
	if err != nil {
		t.Fatalf("load event: %v", err)
	}
	if _, err := store.NewReplayRepository(db.DB).Create(&model.ReplayHistory{
		EventID:     event.ID,
		TriggerType: model.TriggerManual,
		Result:      model.ReplayResultSuccess,
	}); err != nil {
		t.Fatalf("create replay history: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	detailReq := httptest.NewRequest(http.MethodGet, "/api/events/"+strconv.FormatInt(event.ID, 10), nil).WithContext(ctx)
	detailRec := httptest.NewRecorder()
	h.ServeHTTP(detailRec, detailReq)
	if detailRec.Code != http.StatusOK {
		t.Fatalf("event detail: expected 200 within deadline, got %d: %s", detailRec.Code, detailRec.Body.String())
	}

	var detail struct {
		ID         int64 `json:"id"`
		Deliveries []struct {
			EventID        int64  `json:"event_id"`
			AttemptNo      int    `json:"attempt_no"`
			Status         string `json:"status"`
			ResponseStatus int    `json:"response_status"`
		} `json:"deliveries"`
		ReplayHistory []struct {
			EventID     int64  `json:"event_id"`
			TriggerType string `json:"trigger_type"`
			Result      string `json:"result"`
		} `json:"replay_history"`
	}
	if err := json.Unmarshal(detailRec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if detail.ID != event.ID {
		t.Fatalf("expected event id %d, got %d", event.ID, detail.ID)
	}
	if len(detail.Deliveries) != 1 {
		t.Fatalf("expected one delivery, got %d", len(detail.Deliveries))
	}
	delivery := detail.Deliveries[0]
	if delivery.EventID != event.ID || delivery.AttemptNo != 1 || delivery.Status != model.DeliveryStatusSuccess || delivery.ResponseStatus != http.StatusOK {
		t.Fatalf("unexpected delivery: %+v", delivery)
	}
	if len(detail.ReplayHistory) != 1 {
		t.Fatalf("expected one replay history entry, got %d", len(detail.ReplayHistory))
	}
	replay := detail.ReplayHistory[0]
	if replay.EventID != event.ID || replay.TriggerType != model.TriggerManual || replay.Result != model.ReplayResultSuccess {
		t.Fatalf("unexpected replay history: %+v", replay)
	}

	checkCtx, checkCancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer checkCancel()
	var one int
	if err := db.DB.QueryRowContext(checkCtx, "SELECT 1").Scan(&one); err != nil {
		t.Fatalf("database remained blocked after detail request: %v", err)
	}
	if one != 1 {
		t.Fatalf("unexpected database probe result: %d", one)
	}
}
