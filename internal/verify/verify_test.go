package verify

import (
	"strconv"
	"testing"
	"time"
)

func TestSignAndVerify(t *testing.T) {
	v := New()
	payload := []byte(`{"event_id":"e1"}`)
	sig := v.Sign("secret", payload)

	if !v.VerifySignature("secret", sig, payload) {
		t.Fatal("expected valid signature")
	}
	if v.VerifySignature("secret", sig, []byte(`{"event_id":"e2"}`)) {
		t.Fatal("expected signature mismatch for different payload")
	}
	if v.VerifySignature("wrong-secret", sig, payload) {
		t.Fatal("expected signature mismatch for wrong secret")
	}
}

func TestVerifyTimestamp(t *testing.T) {
	v := New()
	now := time.Now()

	ok, err := v.VerifyTimestamp("bad", 300, now)
	if err == nil {
		t.Fatal("expected error for non-numeric timestamp")
	}
	if ok {
		t.Fatal("expected not ok for invalid timestamp")
	}

	ok, err = v.VerifyTimestamp("1700000000", 300, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ok {
		t.Fatal("expected timestamp out of tolerance")
	}

	ok, err = v.VerifyTimestamp(int64str(now.Unix()), 300, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !ok {
		t.Fatal("expected timestamp within tolerance")
	}
}

func int64str(n int64) string {
	return strconv.FormatInt(n, 10)
}
