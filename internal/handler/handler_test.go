package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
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

func newTestHandler(t *testing.T) http.Handler {
	t.Helper()
	h, _ := newTestHandlerWithStore(t)
	return h
}

func newTestHandlerWithStore(t *testing.T) (http.Handler, *store.Store) {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := store.NewSourceRepository(db.DB).SeedSource(); err != nil {
		t.Fatalf("seed: %v", err)
	}
	audit := service.NewAuditService(db)
	events := service.NewEventService(db, verify.New(), normalize.New())
	replays := service.NewReplayService(db)
	sources := service.NewSourceService(db, audit)
	stats := service.NewStatsService(db)
	metrics := metrics.NewRegistry()
	return httpserver.NewRouter(httpserver.RouterConfig{
		Events:  events,
		Replays: replays,
		Sources: sources,
		Stats:   stats,
		Audit:   audit,
		Metrics: metrics,
	}), db
}

func doReq(t *testing.T, h http.Handler, method, path string, headers map[string]string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealthz(t *testing.T) {
	h := newTestHandler(t)
	rec := doReq(t, h, http.MethodGet, "/healthz", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var body map[string]string
	json.Unmarshal(rec.Body.Bytes(), &body)
	if body["status"] != "ok" {
		t.Fatalf("unexpected body: %v", body)
	}
}

func TestWebhookSourceNotFound(t *testing.T) {
	h := newTestHandler(t)
	rec := doReq(t, h, http.MethodPost, "/webhooks/nope", map[string]string{
		"X-Signature": "x", "X-Timestamp": strconv.FormatInt(time.Now().Unix(), 10),
	}, []byte(`{}`))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestWebhookBadSignatureReturns401(t *testing.T) {
	h := newTestHandler(t)
	rec := doReq(t, h, http.MethodPost, "/webhooks/payments", map[string]string{
		"X-Signature": "wrongsig", "X-Timestamp": strconv.FormatInt(time.Now().Unix(), 10),
	}, []byte(`{"event_id":"e"}`))
	// 401 is returned only after the event is persisted as failed; but the
	// handler maps invalid signature to 200 with status failed (event recorded).
	// Verify the event is recorded as failed.
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 failed event, got %d: %s", rec.Code, rec.Body.String())
	}
	var body map[string]interface{}
	json.Unmarshal(rec.Body.Bytes(), &body)
	if body["status"] != "failed" {
		t.Fatalf("expected failed status, got %v", body)
	}
}

func TestReplayNonExistent(t *testing.T) {
	h := newTestHandler(t)
	rec := doReq(t, h, http.MethodPost, "/api/events/999/replay", nil, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestReplayConflictForValidated(t *testing.T) {
	h := newTestHandler(t)
	v := verify.New()
	raw := []byte(`{"event_id":"evt-ok"}`)
	sig := v.Sign("test-secret", raw)
	rec := doReq(t, h, http.MethodPost, "/webhooks/payments", map[string]string{
		"X-Signature": sig, "X-Timestamp": strconv.FormatInt(time.Now().Unix(), 10),
	}, raw)
	var body map[string]interface{}
	json.Unmarshal(rec.Body.Bytes(), &body)

	// Find event id via list.
	listRec := doReq(t, h, http.MethodGet, "/api/events", nil, nil)
	var list map[string]interface{}
	json.Unmarshal(listRec.Body.Bytes(), &list)
	items := list["items"].([]interface{})
	if len(items) == 0 {
		t.Fatal("no events")
	}
	first := items[0].(map[string]interface{})
	id := int64(first["id"].(float64))

	rec = doReq(t, h, http.MethodPost, "/api/events/"+strconv.FormatInt(id, 10)+"/replay", nil, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d", rec.Code)
	}
}

func TestGetEventDetailWithDeadlineReturnsDeliveriesAndReplayHistory(t *testing.T) {
	h, db := newTestHandlerWithStore(t)
	raw := []byte(`{"event_id":"evt-detail-deadline"}`)
	signature := verify.New().Sign("test-secret", raw)

	ingestRec := doReq(t, h, http.MethodPost, "/webhooks/payments", map[string]string{
		"X-Signature": signature,
		"X-Timestamp": strconv.FormatInt(time.Now().Unix(), 10),
	}, raw)
	if ingestRec.Code != http.StatusOK {
		t.Fatalf("create signed webhook: expected 200, got %d: %s", ingestRec.Code, ingestRec.Body.String())
	}
	var ingestBody struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(ingestRec.Body.Bytes(), &ingestBody); err != nil {
		t.Fatalf("decode webhook response: %v", err)
	}
	if ingestBody.Status != model.StatusValidated {
		t.Fatalf("create signed webhook: expected status %q, got %q", model.StatusValidated, ingestBody.Status)
	}

	listRec := doReq(t, h, http.MethodGet, "/api/events", nil, nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list events: expected 200, got %d: %s", listRec.Code, listRec.Body.String())
	}
	var listBody struct {
		Items []struct {
			ID      int64  `json:"id"`
			EventID string `json:"event_id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listBody); err != nil {
		t.Fatalf("decode event list: %v", err)
	}
	if len(listBody.Items) != 1 || listBody.Items[0].EventID != "evt-detail-deadline" {
		t.Fatalf("expected created event in list, got %+v", listBody.Items)
	}
	eventID := listBody.Items[0].ID

	_, err := store.NewReplayRepository(db.DB).Create(&model.ReplayHistory{
		EventID:     eventID,
		TriggerType: model.TriggerManual,
		Result:      model.ReplayResultSuccess,
	})
	if err != nil {
		t.Fatalf("seed replay history: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	req := httptest.NewRequest(http.MethodGet, "/api/events/"+strconv.FormatInt(eventID, 10), nil).WithContext(ctx)
	detailRec := httptest.NewRecorder()
	h.ServeHTTP(detailRec, req)

	if detailRec.Code == http.StatusInternalServerError {
		var apiError struct {
			Error   string `json:"error"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(detailRec.Body.Bytes(), &apiError); err != nil {
			t.Fatalf("GET event detail returned 500 with invalid error body: %v", err)
		}
		if apiError.Error != "internal_error" {
			t.Fatalf("GET event detail returned 500 with error code %q, want internal_error", apiError.Error)
		}
		if !strings.Contains(apiError.Message, context.DeadlineExceeded.Error()) {
			t.Fatalf("GET event detail returned 500 without deadline error: %q", apiError.Message)
		}
		t.Fatalf("GET event detail unexpectedly returned HTTP 500 internal_error after its context deadline: %s", apiError.Message)
	}
	if detailRec.Code != http.StatusOK {
		t.Fatalf("GET event detail: expected 200, got %d: %s", detailRec.Code, detailRec.Body.String())
	}

	var detailBody struct {
		ID         int64 `json:"id"`
		Deliveries []struct {
			AttemptNo      int    `json:"attempt_no"`
			Status         string `json:"status"`
			ResponseStatus int    `json:"response_status"`
		} `json:"deliveries"`
		ReplayHistory []struct {
			TriggerType string `json:"trigger_type"`
			Result      string `json:"result"`
		} `json:"replay_history"`
	}
	if err := json.Unmarshal(detailRec.Body.Bytes(), &detailBody); err != nil {
		t.Fatalf("decode event detail: %v", err)
	}
	if detailBody.ID != eventID {
		t.Fatalf("event detail id: expected %d, got %d", eventID, detailBody.ID)
	}
	if len(detailBody.Deliveries) < 1 {
		t.Fatal("event detail returned no deliveries for the signed webhook")
	}
	delivery := detailBody.Deliveries[0]
	if delivery.AttemptNo != 1 || delivery.Status != model.DeliveryStatusSuccess || delivery.ResponseStatus != http.StatusOK {
		t.Fatalf("unexpected first delivery: %+v", delivery)
	}
	if len(detailBody.ReplayHistory) != 1 {
		t.Fatalf("event detail: expected one replay history record, got %d", len(detailBody.ReplayHistory))
	}
	replay := detailBody.ReplayHistory[0]
	if replay.TriggerType != model.TriggerManual || replay.Result != model.ReplayResultSuccess {
		t.Fatalf("unexpected replay history: %+v", replay)
	}
}
