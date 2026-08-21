package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"webhook-gateway/internal/model"
	"webhook-gateway/internal/service"
)

// Webhook handles POST /webhooks/{source}.
func (h *Handler) Webhook(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "only POST is supported")
		return
	}

	path := strings.TrimPrefix(r.URL.Path, "/webhooks/")
	source := strings.Trim(path, "/")
	if source == "" {
		writeError(w, http.StatusBadRequest, "missing_source", "source name is required")
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "read_error", "failed to read body")
		return
	}

	input := &model.WebhookInput{
		SourceName: source,
		Signature:  r.Header.Get("X-Signature"),
		Timestamp:  r.Header.Get("X-Timestamp"),
		Raw:        body,
		Headers:    sanitizeHeaders(r.Header),
		ReceivedAt: time.Now(),
	}

	start := time.Now()
	result, err := h.events.IngestWebhook(input)
	h.metrics.ObserveLatency(float64(time.Since(start).Milliseconds()))
	if err != nil {
		h.metrics.Errors().Inc(ingestErrorCode(err))
		h.metrics.Requests().Inc(source, "error")
		h.writeIngestError(w, err)
		return
	}
	h.metrics.Requests().Inc(source, result.Status)

	writeJSON(w, http.StatusOK, result)
}

// ingestErrorCode maps an ingest error to a stable metric label.
func ingestErrorCode(err error) string {
	switch {
	case errors.Is(err, service.ErrSourceNotFound):
		return "source_not_found"
	case errors.Is(err, service.ErrSourceDisabled):
		return "source_disabled"
	case errors.Is(err, service.ErrInvalidJSON):
		return "invalid_json"
	case errors.Is(err, service.ErrMissingField):
		return "missing_field"
	case errors.Is(err, service.ErrInvalidSignature):
		return "invalid_signature"
	case errors.Is(err, service.ErrTimestampRange):
		return "timestamp_range"
	case errors.Is(err, service.ErrInvalidTimestamp):
		return "invalid_timestamp"
	default:
		return "internal_error"
	}
}

func (h *Handler) writeIngestError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrSourceNotFound):
		writeError(w, http.StatusNotFound, "source_not_found", "source does not exist")
	case errors.Is(err, service.ErrSourceDisabled):
		writeError(w, http.StatusForbidden, "source_disabled", "source is disabled")
	case errors.Is(err, service.ErrInvalidJSON):
		writeError(w, http.StatusBadRequest, "invalid_json", "request body is not valid JSON")
	case errors.Is(err, service.ErrMissingField) || errors.Is(err, service.ErrInvalidTimestamp):
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
	case errors.Is(err, service.ErrInvalidSignature):
		writeError(w, http.StatusUnauthorized, "invalid_signature", "signature verification failed")
	case errors.Is(err, service.ErrTimestampRange):
		writeError(w, http.StatusForbidden, "timestamp_out_of_range", "timestamp exceeds tolerance")
	default:
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
	}
}

// sanitizeHeaders returns a JSON string of headers with secret values masked.
func sanitizeHeaders(hdr http.Header) string {
	masked := map[string]string{}
	for k, v := range hdr {
		key := strings.ToLower(k)
		if key == "x-signature" {
			masked[k] = "***"
		} else {
			masked[k] = strings.Join(v, ",")
		}
	}
	b, _ := json.Marshal(masked)
	return string(b)
}
