package handler_test

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

func TestSourcesCRUD(t *testing.T) {
	h := newTestHandler(t)

	// Create source.
	body := []byte(`{"name":"gitlab","secret":"gl-secret","signature_algorithm":"sha256","timestamp_tolerance_seconds":60}`)
	rec := doReq(t, h, http.MethodPost, "/api/sources", map[string]string{"Content-Type": "application/json"}, body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var created map[string]interface{}
	json.Unmarshal(rec.Body.Bytes(), &created)
	id := int64(created["id"].(float64))
	// Secret must be redacted in response (absent due to omitempty).
	if s, ok := created["secret"]; ok && s != "" {
		t.Fatalf("secret should be absent/empty in response, got %v", s)
	}

	// List.
	rec = doReq(t, h, http.MethodGet, "/api/sources", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: expected 200, got %d", rec.Code)
	}
	var list []map[string]interface{}
	json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list) < 2 {
		t.Fatalf("expected at least 2 sources, got %d", len(list))
	}

	// Get one.
	rec = doReq(t, h, http.MethodGet, "/api/sources/"+itoa(id), nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get: expected 200, got %d", rec.Code)
	}

	// Update (rename + set algorithm sha512).
	rec = doReq(t, h, http.MethodPut, "/api/sources/"+itoa(id),
		map[string]string{"Content-Type": "application/json"},
		[]byte(`{"name":"gitlab-v2","signature_algorithm":"sha512"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("update: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var updated map[string]interface{}
	json.Unmarshal(rec.Body.Bytes(), &updated)
	if updated["signature_algorithm"] != "HMAC-SHA512" {
		t.Fatalf("expected HMAC-SHA512, got %v", updated["signature_algorithm"])
	}

	// Rotate key.
	rec = doReq(t, h, http.MethodPost, "/api/sources/"+itoa(id)+"/rotate",
		map[string]string{"Content-Type": "application/json"}, []byte(`{"secret":"rotated"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("rotate: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestSourcesCreateDuplicate(t *testing.T) {
	h := newTestHandler(t)
	body := []byte(`{"name":"dupname","secret":"s"}`)
	doReq(t, h, http.MethodPost, "/api/sources", map[string]string{"Content-Type": "application/json"}, body)
	rec := doReq(t, h, http.MethodPost, "/api/sources", map[string]string{"Content-Type": "application/json"}, body)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 duplicate, got %d", rec.Code)
	}
}

func TestStatsEndpoint(t *testing.T) {
	h := newTestHandler(t)
	rec := doReq(t, h, http.MethodGet, "/api/stats", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("stats: expected 200, got %d", rec.Code)
	}
	var body map[string]interface{}
	json.Unmarshal(rec.Body.Bytes(), &body)
	if _, ok := body["today_total"]; !ok {
		t.Fatalf("expected today_total field, got %v", body)
	}
}

func TestAuditEndpoint(t *testing.T) {
	h := newTestHandler(t)
	// Create a source to generate audit entries.
	doReq(t, h, http.MethodPost, "/api/sources",
		map[string]string{"Content-Type": "application/json"}, []byte(`{"name":"audited","secret":"s"}`))

	rec := doReq(t, h, http.MethodGet, "/api/audit", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("audit: expected 200, got %d", rec.Code)
	}
	var body map[string]interface{}
	json.Unmarshal(rec.Body.Bytes(), &body)
	if total, _ := body["total"].(float64); total < 1 {
		t.Fatalf("expected at least 1 audit entry, got %v", body["total"])
	}
}

func TestMetricsEndpoint(t *testing.T) {
	h := newTestHandler(t)
	rec := doReq(t, h, http.MethodGet, "/metrics", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("metrics: expected 200, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "webhook_requests_total") {
		t.Fatal("metrics output missing webhook_requests_total")
	}
}

func itoa(n int64) string {
	return strconv.FormatInt(n, 10)
}
