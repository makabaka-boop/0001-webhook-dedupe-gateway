package queue

import (
	"bytes"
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

func TestWebhookRawPayloadSurvivesNormalizationAndQueueReplay(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.NewSourceRepository(db.DB).SeedSource(); err != nil {
		t.Fatalf("seed payments source: %v", err)
	}

	normalizer := normalize.New()
	events := service.NewEventService(db, verify.New(), normalizer)
	router := httpserver.NewRouter(httpserver.RouterConfig{
		Events:  events,
		Metrics: metrics.NewRegistry(),
	})

	original := []byte(`{"event_id":"evt-alias"}`)
	now := time.Now()
	req := httptest.NewRequest(http.MethodPost, "/webhooks/payments", bytes.NewReader(original))
	req.Header.Set("X-Timestamp", strconv.FormatInt(now.Unix(), 10))
	req.Header.Set("X-Signature", "invalid-signature")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("webhook status = %d, want %d; body=%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var response service.IngestResult
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode webhook response: %v", err)
	}
	if response.EventID != "evt-alias" {
		t.Errorf("response event_id = %q, want %q", response.EventID, "evt-alias")
	}
	if response.Status != model.StatusFailed {
		t.Errorf("response status = %q, want %q", response.Status, model.StatusFailed)
	}

	eventRepo := store.NewEventRepository(db.DB)
	persisted, err := eventRepo.GetByDedupKey(service.DedupKey("payments", "evt-alias"))
	if err != nil {
		t.Fatalf("load persisted event: %v", err)
	}
	detail, err := events.GetDetail(persisted.ID)
	if err != nil {
		t.Fatalf("get event detail: %v", err)
	}
	if detail.Status != model.StatusFailed {
		t.Errorf("detail status = %q, want %q", detail.Status, model.StatusFailed)
	}
	if detail.SignatureValid {
		t.Error("detail signature_valid = true, want false")
	}
	if detail.ErrorCode != "INVALID_SIGNATURE" {
		t.Errorf("detail error_code = %q, want %q", detail.ErrorCode, "INVALID_SIGNATURE")
	}
	if detail.ErrorMessage != service.ErrInvalidSignature.Error() {
		t.Errorf("detail error_message = %q, want %q", detail.ErrorMessage, service.ErrInvalidSignature.Error())
	}
	if len(detail.Deliveries) != 1 {
		t.Fatalf("delivery count = %d, want 1", len(detail.Deliveries))
	}
	if detail.Deliveries[0].Status != model.DeliveryStatusFailed {
		t.Errorf("delivery status = %q, want %q", detail.Deliveries[0].Status, model.DeliveryStatusFailed)
	}
	if detail.Deliveries[0].ResponseStatus != http.StatusUnauthorized {
		t.Errorf("delivery response_status = %d, want %d", detail.Deliveries[0].ResponseStatus, http.StatusUnauthorized)
	}
	if detail.Deliveries[0].ErrorMessage != service.ErrInvalidSignature.Error() {
		t.Errorf("delivery error_message = %q, want %q", detail.Deliveries[0].ErrorMessage, service.ErrInvalidSignature.Error())
	}
	if detail.RawPayload != string(original) {
		t.Errorf("GetDetail RawPayload = %q, want original %q", detail.RawPayload, original)
	}
	if !json.Valid([]byte(detail.NormalizedPayload)) {
		t.Errorf("normalized payload is not valid JSON: %q", detail.NormalizedPayload)
	}

	queueRepo := store.NewQueueRepository(db.DB)
	queued, err := queueRepo.GetByEventID(persisted.ID)
	if err != nil {
		t.Fatalf("load failure queue item: %v", err)
	}
	if queued.Status != model.QueueStatusPending {
		t.Fatalf("initial queue status = %q, want %q", queued.Status, model.QueueStatusPending)
	}
	if _, err := db.DB.Exec(`UPDATE failure_queue SET max_retries = 2 WHERE id = ?`, queued.ID); err != nil {
		t.Fatalf("configure queue attempts: %v", err)
	}
	queued, err = queueRepo.GetByEventID(persisted.ID)
	if err != nil {
		t.Fatalf("reload failure queue item: %v", err)
	}

	worker := NewWorker(db, normalizer, 1, 2, NewExponentialBackoff(time.Millisecond, 1, time.Millisecond))
	worker.process(queued, now.Add(2*time.Second))
	afterFirstAttempt, err := queueRepo.GetByEventID(persisted.ID)
	if err != nil {
		t.Fatalf("load queue item after first attempt: %v", err)
	}
	if afterFirstAttempt.Status != model.QueueStatusSucceeded {
		t.Errorf("queue status after first replay = %q, want %q", afterFirstAttempt.Status, model.QueueStatusSucceeded)
	}
	if afterFirstAttempt.RetryCount != 0 {
		t.Errorf("retry_count after first replay = %d, want 0", afterFirstAttempt.RetryCount)
	}
	if afterFirstAttempt.Status == model.QueueStatusPending {
		worker.process(afterFirstAttempt, now.Add(3*time.Second))
	}

	finalQueue, err := queueRepo.GetByEventID(persisted.ID)
	if err != nil {
		t.Fatalf("load final queue item: %v", err)
	}
	if finalQueue.Status != model.QueueStatusSucceeded {
		t.Errorf("final queue status = %q, want %q", finalQueue.Status, model.QueueStatusSucceeded)
	}
	if finalQueue.Status == model.QueueStatusDead {
		t.Error("queue item reached dead after replaying the stored raw payload")
	}
	if finalQueue.RetryCount != 0 {
		t.Errorf("queue retry_count = %d, want 0", finalQueue.RetryCount)
	}

	finalDetail, err := events.GetDetail(persisted.ID)
	if err != nil {
		t.Fatalf("get final event detail: %v", err)
	}
	if finalDetail.Status != model.StatusValidated {
		t.Errorf("event status after queue processing = %q, want %q", finalDetail.Status, model.StatusValidated)
	}
	if finalDetail.RawPayload != string(original) {
		t.Errorf("RawPayload after queue processing = %q, want original %q", finalDetail.RawPayload, original)
	}
	if len(finalDetail.Replays) != 1 {
		t.Errorf("automatic replay history count = %d, want 1", len(finalDetail.Replays))
	} else {
		if finalDetail.Replays[0].TriggerType != model.TriggerAuto {
			t.Errorf("replay trigger_type = %q, want %q", finalDetail.Replays[0].TriggerType, model.TriggerAuto)
		}
		if finalDetail.Replays[0].Result != model.ReplayResultSuccess {
			t.Errorf("replay result = %q, want %q", finalDetail.Replays[0].Result, model.ReplayResultSuccess)
		}
	}
}
