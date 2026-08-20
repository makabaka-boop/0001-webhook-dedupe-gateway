package config

import "os"

// Config holds runtime configuration loaded from environment variables.
type Config struct {
	Port               string
	DBPath             string
	RetryInterval      int
	MaxRetries         int
	RateLimit          int
	RateLimitWindowSec int
	BackoffBaseSec     int
	BackoffMaxSec      int
}

// Load reads configuration from environment with sensible defaults.
func Load() Config {
	return Config{
		Port:               getenv("PORT", "8080"),
		DBPath:             getenv("DB_PATH", "webhook.db"),
		RetryInterval:      getenvInt("RETRY_INTERVAL_SECONDS", 10),
		MaxRetries:         getenvInt("MAX_RETRIES", 5),
		RateLimit:          getenvInt("RATE_LIMIT", 100),
		RateLimitWindowSec: getenvInt("RATE_LIMIT_WINDOW_SECONDS", 60),
		BackoffBaseSec:     getenvInt("BACKOFF_BASE_SECONDS", 1),
		BackoffMaxSec:      getenvInt("BACKOFF_MAX_SECONDS", 300),
	}
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func getenvInt(key string, def int) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	var n int
	for _, c := range v {
		if c < '0' || c > '9' {
			return def
		}
		n = n*10 + int(c-'0')
	}
	return n
}
