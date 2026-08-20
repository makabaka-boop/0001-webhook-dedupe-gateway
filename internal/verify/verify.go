package verify

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"time"
)

// Verifier validates HMAC-SHA256 signatures and timestamp tolerance.
type Verifier struct{}

func New() *Verifier { return &Verifier{} }

// Sign computes the expected HMAC-SHA256 hex signature for a payload.
func (v *Verifier) Sign(secret string, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifySignature reports whether the provided signature matches the payload
// using HMAC-SHA256.
func (v *Verifier) VerifySignature(secret, provided string, payload []byte) bool {
	expected := v.Sign(secret, payload)
	return hmac.Equal([]byte(expected), []byte(provided))
}

// VerifyWithAlgorithm reports whether the provided signature matches the
// payload signed with the named algorithm (canonicalized by the factory).
func (v *Verifier) VerifyWithAlgorithm(algorithm, secret, provided string, payload []byte) bool {
	return VerifyAlgorithm(algorithm, secret, provided, payload)
}

// VerifyTimestamp reports whether the given Unix timestamp is within tolerance.
func (v *Verifier) VerifyTimestamp(tsHeader string, toleranceSeconds int, now time.Time) (bool, error) {
	ts, err := strconv.ParseInt(tsHeader, 10, 64)
	if err != nil {
		return false, err
	}
	diff := now.Unix() - ts
	if diff < 0 {
		diff = -diff
	}
	return diff <= int64(toleranceSeconds), nil
}
