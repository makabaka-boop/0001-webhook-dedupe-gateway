package queue

import (
	"math"
	"time"
)

// BackoffStrategy computes the delay before the next retry attempt based on
// the number of failures already observed. It is injectable so the worker can
// be configured with different retry policies.
type BackoffStrategy interface {
	// Delay returns the wait duration for the (retryCount+1)-th attempt.
	Delay(retryCount int) time.Duration
}

// ExponentialBackoff implements classic exponential backoff with a fixed
// base, multiplier and maximum cap.
type ExponentialBackoff struct {
	Base   time.Duration
	Factor float64
	Max    time.Duration
}

// NewExponentialBackoff constructs a backoff with sane defaults.
func NewExponentialBackoff(base time.Duration, factor float64, max time.Duration) *ExponentialBackoff {
	if base <= 0 {
		base = time.Second
	}
	if factor <= 0 {
		factor = 2
	}
	return &ExponentialBackoff{Base: base, Factor: factor, Max: max}
}

// Delay computes min(base * factor^n, max).
func (b *ExponentialBackoff) Delay(retryCount int) time.Duration {
	if retryCount < 0 {
		retryCount = 0
	}
	d := float64(b.Base) * math.Pow(b.Factor, float64(retryCount))
	if b.Max > 0 && time.Duration(d) > b.Max {
		return b.Max
	}
	return time.Duration(d)
}

// NextRetryAt returns the absolute time at which the next retry should fire,
// given the current time and the number of completed retries.
func NextRetryAt(now time.Time, strategy BackoffStrategy, retryCount int) time.Time {
	return now.Add(strategy.Delay(retryCount))
}
