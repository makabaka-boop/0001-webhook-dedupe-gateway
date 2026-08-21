package queue

import (
	"bytes"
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

type webhookResponse struct {
	EventID string `json:"event_id"`
	Status  string `json:"status"`
}

type eventDetailResponse struct {
	RawPayload        string                 `json:"raw_payload"`
	NormalizedPayload string                 `json:"normalized_payload"`
	Status            string                 `json:"status"`
	SignatureValid    bool                   `json:"signature_valid"`
	ReplayHistory     []*model.ReplayHistory `json:"replay_history"`
}

type replayResponse struct {
	ReplayID int64  `json:"replay_id"`
	Status   string `json:"status"`
}

func TestPaymentWebhookPreservesSignedRawPayloadThroughReplay(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.NewSourceRepository(db.DB).SeedSource(); err != nil {
		t.Fatalf("seed source: %v", err)
	}

	normalizer := normalize.New()
	audit := service.NewAuditService(db)
	router := httpserver.NewRouter(httpserver.RouterConfig{
		Events:  service.NewEventService(db, verify.New(), normalizer),
		Replays: service.NewReplayService(db),
		Sources: service.NewSourceService(db, audit),
		Stats:   service.NewStatsService(db),
		Audit:   audit,
		Metrics: metrics.NewRegistry(),
	})

	requestBody := append(
		[]byte(`{"event_id":"evt-alias-1","type":"payment","amount":100}`),
		bytes.Repeat([]byte(" "), 8192)...,
	)
	now := time.Now()
	headers := map[string]string{
		"X-Signature": verify.New().Sign("test-secret", requestBody),
		"X-Timestamp": strconv.FormatInt(now.Unix(), 10),
	}

	ingest := sendQueueTestRequest(t, router, http.MethodPost, "/webhooks/payments", headers, requestBody)
	if ingest.Code != http.StatusOK {
		t.Fatalf("POST webhook status = %d, want %d: %s", ingest.Code, http.StatusOK, ingest.Body.String())
	}
	var ingestBody webhookResponse
	decodeQueueTestJSON(t, ingest, &ingestBody)
	if ingestBody.EventID != "evt-alias-1" {
		t.Errorf("POST webhook event_id = %q, want %q", ingestBody.EventID, "evt-alias-1")
	}
	if ingestBody.Status != model.StatusValidated {
		t.Errorf("POST webhook status = %q, want %q for signature over complete body", ingestBody.Status, model.StatusValidated)
	}

	event, err := store.NewEventRepository(db.DB).GetByDedupKey(service.DedupKey("payments", "evt-alias-1"))
	if err != nil {
		t.Fatalf("load persisted event: %v", err)
	}
	if event.RawPayload != string(requestBody) {
		t.Errorf("repository raw_payload differs from signed request body: got prefix %q, want prefix %q (lengths %d and %d)",
			payloadPrefix(event.RawPayload), payloadPrefix(string(requestBody)), len(event.RawPayload), len(requestBody))
	}

	detail := getQueueTestEvent(t, router, event.ID)
	if detail.RawPayload != string(requestBody) {
		t.Errorf("GET /api/events/{id} raw_payload differs from request body: got prefix %q, want prefix %q (lengths %d and %d)",
			payloadPrefix(detail.RawPayload), payloadPrefix(string(requestBody)), len(detail.RawPayload), len(requestBody))
	}
	if detail.Status != model.StatusValidated {
		t.Errorf("GET /api/events/{id} status = %q, want %q", detail.Status, model.StatusValidated)
	}
	if !detail.SignatureValid {
		t.Error("GET /api/events/{id} signature_valid = false, want true")
	}

	if _, err := db.DB.Exec(`UPDATE events SET status = ?, signature_valid = 0 WHERE id = ?`, model.StatusFailed, event.ID); err != nil {
		t.Fatalf("make event replayable: %v", err)
	}
	replay := sendQueueTestRequest(t, router, http.MethodPost, "/api/events/"+strconv.FormatInt(event.ID, 10)+"/replay", nil, nil)
	if replay.Code != http.StatusOK {
		t.Fatalf("POST replay status = %d, want %d: %s", replay.Code, http.StatusOK, replay.Body.String())
	}
	var replayBody replayResponse
	decodeQueueTestJSON(t, replay, &replayBody)
	if replayBody.ReplayID <= 0 {
		t.Errorf("POST replay replay_id = %d, want a persisted replay id", replayBody.ReplayID)
	}
	if replayBody.Status != model.QueueStatusPending {
		t.Errorf("POST replay status = %q, want %q", replayBody.Status, model.QueueStatusPending)
	}

	item, err := store.NewQueueRepository(db.DB).GetByEventID(event.ID)
	if err != nil {
		t.Fatalf("load queued replay: %v", err)
	}
	NewWorker(db, normalizer, 1, 5, nil).process(item, time.Now())

	replayed := getQueueTestEvent(t, router, event.ID)
	if replayed.RawPayload != string(requestBody) {
		t.Errorf("raw_payload changed after replay: got prefix %q, want prefix %q (lengths %d and %d)",
			payloadPrefix(replayed.RawPayload), payloadPrefix(string(requestBody)), len(replayed.RawPayload), len(requestBody))
	}
	if replayed.Status != model.StatusValidated {
		t.Errorf("replayed event status = %q, want %q", replayed.Status, model.StatusValidated)
	}
	if !replayed.SignatureValid {
		t.Error("replayed event signature_valid = false, want true")
	}

	expectedNormalized, err := normalizer.Normalize("payments", requestBody)
	if err != nil {
		t.Fatalf("normalize original request body: %v", err)
	}
	expectedNormalizedJSON, err := json.Marshal(expectedNormalized)
	if err != nil {
		t.Fatalf("marshal expected normalized payload: %v", err)
	}
	if replayed.NormalizedPayload != string(expectedNormalizedJSON) {
		t.Errorf("replay normalized_payload was not derived from the original request body: got %s, want %s",
			replayed.NormalizedPayload, expectedNormalizedJSON)
	}
	if len(replayed.ReplayHistory) != 2 {
		t.Errorf("replay_history length = %d, want 2 manual and automatic entries", len(replayed.ReplayHistory))
	} else {
		if replayed.ReplayHistory[0].TriggerType != model.TriggerManual || replayed.ReplayHistory[0].Result != model.ReplayResultSuccess {
			t.Errorf("manual replay history = (%q, %q), want (%q, %q)", replayed.ReplayHistory[0].TriggerType, replayed.ReplayHistory[0].Result, model.TriggerManual, model.ReplayResultSuccess)
		}
		if replayed.ReplayHistory[1].TriggerType != model.TriggerAuto || replayed.ReplayHistory[1].Result != model.ReplayResultSuccess {
			t.Errorf("worker replay history = (%q, %q), want (%q, %q)", replayed.ReplayHistory[1].TriggerType, replayed.ReplayHistory[1].Result, model.TriggerAuto, model.ReplayResultSuccess)
		}
	}
}

func sendQueueTestRequest(t *testing.T, h http.Handler, method, path string, headers map[string]string, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	recorder := httptest.NewRecorder()
	h.ServeHTTP(recorder, req)
	return recorder
}

func getQueueTestEvent(t *testing.T, h http.Handler, eventID int64) eventDetailResponse {
	t.Helper()
	recorder := sendQueueTestRequest(t, h, http.MethodGet, "/api/events/"+strconv.FormatInt(eventID, 10), nil, nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET event status = %d, want %d: %s", recorder.Code, http.StatusOK, recorder.Body.String())
	}
	var detail eventDetailResponse
	decodeQueueTestJSON(t, recorder, &detail)
	return detail
}

func decodeQueueTestJSON(t *testing.T, recorder *httptest.ResponseRecorder, dst interface{}) {
	t.Helper()
	if err := json.Unmarshal(recorder.Body.Bytes(), dst); err != nil {
		t.Fatalf("decode response %q: %v", recorder.Body.String(), err)
	}
}

func payloadPrefix(payload string) string {
	return strings.TrimSpace(payload[:min(len(payload), 160)])
}
