package handler_test

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"webhook-gateway/internal/verify"
)

// TestListRedactionDoesNotClobberSecret reproduces the source-list cache
// pollution bug: listing sources redacts secrets in place on the shared cache
// pointers, a subsequent PUT without a secret writes the now-empty secret back
// to SQLite, and a webhook signed with the original secret then fails
// signature verification and lands in the failed state.
func TestListRedactionDoesNotClobberSecret(t *testing.T) {
	h := newTestHandler(t)

	const secret = "top-secret-value"
	const sourceName = "my-source"

	// 1. Create a source with a known secret.
	body := []byte(`{"name":"` + sourceName + `","secret":"` + secret + `"}`)
	rec := doReq(t, h, http.MethodPost, "/api/sources",
		map[string]string{"Content-Type": "application/json"}, body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var created map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("create response json: %v", err)
	}
	id := int64(created["id"].(float64))

	// 2. List sources: this populates the shared cache and redacts secrets.
	rec = doReq(t, h, http.MethodGet, "/api/sources", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3. Update the source with only a name, no secret. Keeping the algorithm
	// unchanged ensures the original HMAC-SHA256 signature below stays comparable.
	rec = doReq(t, h, http.MethodPut, "/api/sources/"+itoa(id),
		map[string]string{"Content-Type": "application/json"},
		[]byte(`{"name":"`+sourceName+`-renamed"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("update: expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. A webhook signed with the original secret must still validate.
	v := verify.New()
	raw := []byte(`{"event_id":"evt-1","type":"test","timestamp":` + strconv.FormatInt(time.Now().Unix(), 10) + `}`)
	sig := v.Sign(secret, raw)
	rec = doReq(t, h, http.MethodPost, "/webhooks/"+sourceName+"-renamed", map[string]string{
		"X-Signature": sig,
		"X-Timestamp": strconv.FormatInt(time.Now().Unix(), 10),
	}, raw)

	var ingest map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &ingest); err != nil {
		t.Fatalf("webhook response json: %v", err)
	}
	if status, _ := ingest["status"].(string); status != "validated" {
		t.Fatalf("expected validated status for correctly-signed webhook, got %q (full body: %s)", status, rec.Body.String())
	}
}
