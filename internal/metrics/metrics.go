package metrics

import (
	"fmt"
	"net/http"
	"sort"
	"sync"
	"time"
)

// Counter is a monotonic labelled counter exposed via the metrics endpoint.
type Counter struct {
	mu     sync.RWMutex
	vals   map[string]uint64
	name   string
	help   string
	labels []string
}

// NewCounter constructs a Counter with a fixed label set.
func NewCounter(name, help string, labels ...string) *Counter {
	return &Counter{name: name, help: help, labels: labels, vals: map[string]uint64{}}
}

// Inc increments the counter for the given label values.
func (c *Counter) Inc(labelValues ...string) {
	key := joinLabels(c.labels, labelValues)
	c.mu.Lock()
	c.vals[key]++
	c.mu.Unlock()
}

// Add increments the counter by an arbitrary amount.
func (c *Counter) Add(n uint64, labelValues ...string) {
	key := joinLabels(c.labels, labelValues)
	c.mu.Lock()
	c.vals[key] += n
	c.mu.Unlock()
}

// Registry holds the set of Prometheus-style metrics exposed by the server.
type Registry struct {
	counters   []*Counter
	requestDur *durationSummary
	startedAt  time.Time
}

type durationSummary struct {
	mu      sync.Mutex
	count   uint64
	totalMS float64
}

// NewRegistry constructs a metrics registry with the standard webhook metrics.
func NewRegistry() *Registry {
	r := &Registry{startedAt: time.Now()}
	r.counters = []*Counter{
		NewCounter("webhook_requests_total", "Total webhook deliveries by source and status.", "source", "status"),
		NewCounter("webhook_errors_total", "Total webhook errors by error code.", "code"),
		NewCounter("webhook_replays_total", "Total replays by trigger type.", "trigger"),
	}
	r.requestDur = &durationSummary{}
	return r
}

// Requests returns the request counter keyed by source and status.
func (r *Registry) Requests() *Counter { return r.counters[0] }

// Errors returns the error counter keyed by error code.
func (r *Registry) Errors() *Counter { return r.counters[1] }

// Replays returns the replay counter keyed by trigger type.
func (r *Registry) Replays() *Counter { return r.counters[2] }

// ObserveLatency records a delivery latency in milliseconds.
func (r *Registry) ObserveLatency(ms float64) {
	r.requestDur.mu.Lock()
	r.requestDur.count++
	r.requestDur.totalMS += ms
	r.requestDur.mu.Unlock()
}

// Handler serves the metrics in Prometheus text exposition format.
func (r *Registry) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		for _, c := range r.counters {
			fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s counter\n", c.name, c.help, c.name)
			c.mu.RLock()
			keys := make([]string, 0, len(c.vals))
			for k := range c.vals {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				fmt.Fprintf(w, "%s{%s} %d\n", c.name, k, c.vals[k])
			}
			c.mu.RUnlock()
		}
		r.requestDur.mu.Lock()
		fmt.Fprintf(w, "# HELP webhook_latency_ms_sum Total delivery latency.\n# TYPE webhook_latency_ms_sum summary\nwebhook_latency_ms_sum %.0f\n", r.requestDur.totalMS)
		fmt.Fprintf(w, "webhook_latency_ms_count %d\n", r.requestDur.count)
		r.requestDur.mu.Unlock()
		fmt.Fprintf(w, "webhook_uptime_seconds %d\n", int64(time.Since(r.startedAt).Seconds()))
	})
}

func joinLabels(names, values []string) string {
	if len(values) != len(names) {
		return ""
	}
	out := ""
	for i, n := range names {
		if i > 0 {
			out += ","
		}
		out += fmt.Sprintf(`%s="%s"`, n, escapeLabel(values[i]))
	}
	return out
}

func escapeLabel(v string) string {
	b := make([]byte, 0, len(v))
	for i := 0; i < len(v); i++ {
		switch v[i] {
		case '\\':
			b = append(b, '\\', '\\')
		case '"':
			b = append(b, '\\', '"')
		case '\n':
			b = append(b, '\\', 'n')
		default:
			b = append(b, v[i])
		}
	}
	return string(b)
}
