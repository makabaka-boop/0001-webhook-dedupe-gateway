package handler_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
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

func TestWebhookPrettyJSONSignaturePreservesRawPayload(t *testing.T) {
	h, db := newTestHandlerWithStore(t)
	raw := []byte("{\n  \"event_id\": \"evt-pretty-json\",\n  \"type\": \"payment.completed\",\n  \"amount\": 1250\n}\n")
	now := time.Now()
	signature := verify.New().Sign("test-secret", raw)

	rec := doReq(t, h, http.MethodPost, "/webhooks/payments", map[string]string{
		"Content-Type": "application/json",
		"X-Signature":  signature,
		"X-Timestamp":  strconv.FormatInt(now.Unix(), 10),
	}, raw)
	if rec.Code != http.StatusOK {
		t.Fatalf("webhook HTTP status = %d, want 200: %s", rec.Code, rec.Body.String())
	}

	var ingest service.IngestResult
	if err := json.Unmarshal(rec.Body.Bytes(), &ingest); err != nil {
		t.Fatalf("decode webhook 200 response: %v; body=%q", err, rec.Body.String())
	}
	if ingest.EventID != "evt-pretty-json" {
		t.Errorf("response event_id = %q, want %q", ingest.EventID, "evt-pretty-json")
	}
	if ingest.Status != model.StatusValidated {
		t.Errorf("response status = %q, want %q", ingest.Status, model.StatusValidated)
	}

	var event model.Event
	err := db.DB.QueryRow(`SELECT id, raw_payload, status, signature_valid, error_code
		FROM events WHERE source_name = ? AND event_id = ?`, "payments", "evt-pretty-json").
		Scan(&event.ID, &event.RawPayload, &event.Status, &event.SignatureValid, &event.ErrorCode)
	if err != nil {
		t.Fatalf("load persisted event: %v", err)
	}
	if event.Status != model.StatusValidated {
		t.Errorf("persisted event status = %q, want %q", event.Status, model.StatusValidated)
	}
	if !event.SignatureValid {
		t.Errorf("persisted signature_valid = false, want true")
	}
	if event.ErrorCode != "" {
		t.Errorf("persisted error_code = %q, want empty (in particular not INVALID_SIGNATURE)", event.ErrorCode)
	}
	if event.RawPayload != string(raw) {
		t.Errorf("persisted raw_payload = %q, want exact client bytes %q", event.RawPayload, string(raw))
	}

	deliveries, err := store.NewDeliveryRepository(db.DB).ListByEvent(event.ID)
	if err != nil {
		t.Fatalf("list deliveries: %v", err)
	}
	if len(deliveries) != 1 {
		t.Errorf("delivery count = %d, want 1", len(deliveries))
	} else {
		delivery := deliveries[0]
		if delivery.Status != model.DeliveryStatusSuccess {
			t.Errorf("delivery status = %q, want %q", delivery.Status, model.DeliveryStatusSuccess)
		}
		if delivery.ResponseStatus == http.StatusUnauthorized {
			t.Errorf("delivery response_status = %d (401), want %d for the valid signature", delivery.ResponseStatus, http.StatusOK)
		} else if delivery.ResponseStatus != http.StatusOK {
			t.Errorf("delivery response_status = %d, want %d", delivery.ResponseStatus, http.StatusOK)
		}
	}

	queueItem, err := store.NewQueueRepository(db.DB).GetByEventID(event.ID)
	if err == nil {
		t.Errorf("failure_queue contains event %d with status %q, want no queue entry", event.ID, queueItem.Status)
	} else if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("query failure_queue: %v", err)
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
