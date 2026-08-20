package verify

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha512"
	"encoding/hex"
	"testing"
)

func TestCanonicalAlgorithm(t *testing.T) {
	cases := map[string]string{
		"HMAC-SHA256":       AlgorithmSHA256,
		"hmac-sha256":       AlgorithmSHA256,
		"SHA256":            AlgorithmSHA256,
		"HMAC-SHA1":         AlgorithmSHA1,
		"sha1":              AlgorithmSHA1,
		"HMAC-SHA512":       AlgorithmSHA512,
		"sha512":            AlgorithmSHA512,
		"":                  AlgorithmSHA256,
		"unknown-algorithm": AlgorithmSHA256,
	}
	for in, want := range cases {
		if got := CanonicalAlgorithm(in); got != want {
			t.Errorf("CanonicalAlgorithm(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSignAlgorithmSHA1(t *testing.T) {
	secret := "topsecret"
	payload := []byte(`{"event_id":"e1"}`)
	mac := hmac.New(sha1.New, []byte(secret))
	mac.Write(payload)
	want := hex.EncodeToString(mac.Sum(nil))

	if got := SignAlgorithm(AlgorithmSHA1, secret, payload); got != want {
		t.Fatalf("SignAlgorithm SHA1 = %q, want %q", got, want)
	}
	if !VerifyAlgorithm(AlgorithmSHA1, secret, want, payload) {
		t.Fatal("expected SHA1 signature to verify")
	}
	if VerifyAlgorithm(AlgorithmSHA1, secret, want, []byte(`{"event_id":"e2"}`)) {
		t.Fatal("expected SHA1 signature mismatch for different payload")
	}
}

func TestSignAlgorithmSHA512(t *testing.T) {
	secret := "topsecret"
	payload := []byte(`{"event_id":"e1"}`)
	mac := hmac.New(sha512.New, []byte(secret))
	mac.Write(payload)
	want := hex.EncodeToString(mac.Sum(nil))

	if got := SignAlgorithm(AlgorithmSHA512, secret, payload); got != want {
		t.Fatalf("SignAlgorithm SHA512 = %q, want %q", got, want)
	}
	if !VerifyAlgorithm(AlgorithmSHA512, secret, want, payload) {
		t.Fatal("expected SHA512 signature to verify")
	}
}

func TestVerifierVerifyWithAlgorithm(t *testing.T) {
	v := New()
	payload := []byte(`{"event_id":"e1"}`)
	sig := SignAlgorithm(AlgorithmSHA1, "s", payload)
	if !v.VerifyWithAlgorithm(AlgorithmSHA1, "s", sig, payload) {
		t.Fatal("expected VerifyWithAlgorithm to succeed for SHA1")
	}
}
