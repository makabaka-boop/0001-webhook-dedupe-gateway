package verify

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"hash"
	"strings"
)

// Algorithm names supported for signature computation.
const (
	AlgorithmSHA256 = "HMAC-SHA256"
	AlgorithmSHA1   = "HMAC-SHA1"
	AlgorithmSHA512 = "HMAC-SHA512"
)

// Algorithm normalizes lowercase variants of a signature algorithm name to
// the canonical spelling used throughout the system.
func CanonicalAlgorithm(name string) string {
	switch strings.ToUpper(strings.TrimSpace(name)) {
	case "SHA1", "HMAC-SHA1", "HMAC-SHA_1":
		return AlgorithmSHA1
	case "SHA512", "HMAC-SHA512", "HMAC-SHA_512":
		return AlgorithmSHA512
	default:
		return AlgorithmSHA256
	}
}

// newHash returns the hash constructor backing a canonical algorithm name.
func newHash(algorithm string) func() hash.Hash {
	switch algorithm {
	case AlgorithmSHA1:
		return sha1.New
	case AlgorithmSHA512:
		return sha512.New
	default:
		return sha256.New
	}
}

// SignAlgorithm computes the HMAC hex signature for a payload using the
// provided algorithm name (falling back to HMAC-SHA256 for unknown names).
func SignAlgorithm(algorithm, secret string, payload []byte) string {
	mac := hmac.New(newHash(CanonicalAlgorithm(algorithm)), []byte(secret))
	mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifyAlgorithm reports whether the provided signature matches the payload
// signed with the named algorithm.
func VerifyAlgorithm(algorithm, secret, provided string, payload []byte) bool {
	expected := SignAlgorithm(algorithm, secret, payload)
	return hmac.Equal([]byte(expected), []byte(provided))
}
