package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Port             string
	AllowedOrigins   []string
	PollInterval     time.Duration
	RateLimitBackoff time.Duration
	MaxFlights       int
	MaxConnsPerIP    int
	MaxTotalConns    int
	LogFormat        string // "json" | "" (text)
}

func Load() Config {
	return Config{
		Port:             getEnv("PORT", "8080"),
		AllowedOrigins:   strings.Split(getEnv("ALLOWED_ORIGINS", "http://localhost:5173,http://localhost:3000"), ","),
		PollInterval:     getDuration("POLL_INTERVAL", 15*time.Second),
		RateLimitBackoff: getDuration("RATE_LIMIT_BACKOFF", 60*time.Second),
		MaxFlights:       getInt("MAX_FLIGHTS", 1000),
		MaxConnsPerIP:    getInt("MAX_CONNS_PER_IP", 10),
		MaxTotalConns:    getInt("MAX_TOTAL_CONNS", 5000),
		LogFormat:        getEnv("LOG_FORMAT", ""),
	}
}

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func getInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func getDuration(key string, def time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return def
}
