package queue

import (
	"testing"
	"time"
)

func TestExponentialBackoffDefault(t *testing.T) {
	b := NewExponentialBackoff(time.Second, 2, 0)
	cases := []struct {
		n    int
		want time.Duration
	}{
		{0, time.Second},
		{1, 2 * time.Second},
		{2, 4 * time.Second},
		{3, 8 * time.Second},
	}
	for _, c := range cases {
		if got := b.Delay(c.n); got != c.want {
			t.Errorf("Delay(%d) = %s, want %s", c.n, got, c.want)
		}
	}
}

func TestExponentialBackoffCapped(t *testing.T) {
	b := NewExponentialBackoff(time.Second, 2, 10*time.Second)
	if got := b.Delay(10); got != 10*time.Second {
		t.Errorf("Delay(10) = %s, want 10s cap", got)
	}
}

func TestExponentialBackoffNegativeRetryCount(t *testing.T) {
	b := NewExponentialBackoff(time.Second, 2, 0)
	if got := b.Delay(-5); got != time.Second {
		t.Errorf("Delay(-5) = %s, want 1s (clamped to 0)", got)
	}
}

func TestNextRetryAt(t *testing.T) {
	b := NewExponentialBackoff(2*time.Second, 2, 0)
	now := time.Unix(1000, 0)
	got := NextRetryAt(now, b, 1)
	want := now.Add(4 * time.Second)
	if !got.Equal(want) {
		t.Errorf("NextRetryAt = %s, want %s", got, want)
	}
}
