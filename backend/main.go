package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"

	"realtime-flight-monitor/config"
	"realtime-flight-monitor/handlers"
	"realtime-flight-monitor/models"
	"realtime-flight-monitor/services"
)

var startTime = time.Now()

// AppState holds runtime stats shared between the poller and the health endpoint.
type AppState struct {
	mu          sync.RWMutex
	lastPoll    time.Time
	flightCount int
}

func (s *AppState) set(count int, t time.Time) {
	s.mu.Lock()
	s.flightCount = count
	s.lastPoll = t
	s.mu.Unlock()
}

func (s *AppState) get() (count int, lastPoll time.Time) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.flightCount, s.lastPoll
}

func main() {
	cfg := config.Load()

	// ── Structured logging ───────────────────────────────────────────────────
	var logHandler slog.Handler
	if cfg.LogFormat == "json" {
		logHandler = slog.NewJSONHandler(os.Stdout, nil)
	} else {
		logHandler = slog.NewTextHandler(os.Stdout, nil)
	}
	slog.SetDefault(slog.New(logHandler))

	slog.Info("starting flight monitor",
		"poll_interval", cfg.PollInterval,
		"max_flights", cfg.MaxFlights,
		"max_conns_per_ip", cfg.MaxConnsPerIP,
		"max_total_conns", cfg.MaxTotalConns,
	)

	// ── WebSocket Hub ────────────────────────────────────────────────────────
	hub := handlers.NewHub(cfg)
	go hub.Run()

	// ── App state (for health endpoint) ─────────────────────────────────────
	state := &AppState{}

	// ── HTTP client shared across all polls ──────────────────────────────────
	httpClient := &http.Client{Timeout: 12 * time.Second}

	// ── ADS-B Exchange poller ────────────────────────────────────────────────
	go func() {
		poll := func() {
			flights, err := services.FetchFlights(httpClient, cfg.MaxFlights)
			if err != nil {
				if errors.Is(err, services.ErrRateLimited) {
					slog.Warn("poller: rate limited", "backoff", cfg.RateLimitBackoff)
					time.Sleep(cfg.RateLimitBackoff)
				} else {
					slog.Error("poller: fetch error", "err", err)
				}
				return
			}
			now := time.Now()
			state.set(len(flights), now)
			hub.Broadcast(models.WSMessage{
				Type:    "flights",
				Flights: flights,
				Count:   len(flights),
				At:      now.Unix(),
			})
			slog.Info("poller: broadcast",
				"flights", len(flights),
				"clients", hub.ClientCount(),
			)
		}

		poll() // immediate fetch on startup
		ticker := time.NewTicker(cfg.PollInterval)
		defer ticker.Stop()
		for range ticker.C {
			poll()
		}
	}()

	// ── Gin router ───────────────────────────────────────────────────────────
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())
	// Trust localhost and Docker bridge range so X-Real-IP / X-Forwarded-For
	// headers from nginx are accepted.
	r.SetTrustedProxies([]string{"127.0.0.1", "::1", "172.16.0.0/12"})

	r.Use(cors.New(cors.Config{
		AllowOrigins: cfg.AllowedOrigins,
		AllowMethods: []string{"GET", "OPTIONS"},
		AllowHeaders: []string{"Origin", "Content-Type"},
		MaxAge:       12 * time.Hour,
	}))

	r.GET("/api/health", func(c *gin.Context) {
		count, lastPoll := state.get()
		lastPollStr := ""
		if !lastPoll.IsZero() {
			lastPollStr = lastPoll.UTC().Format(time.RFC3339)
		}
		c.JSON(http.StatusOK, gin.H{
			"status":       "ok",
			"uptime_s":     int(time.Since(startTime).Seconds()),
			"clients":      hub.ClientCount(),
			"last_poll":    lastPollStr,
			"flight_count": count,
		})
	})

	r.GET("/ws", func(c *gin.Context) {
		hub.ServeWS(c.Writer, c.Request)
	})

	// ── HTTP server ──────────────────────────────────────────────────────────
	srv := &http.Server{
		Addr:    ":" + cfg.Port,
		Handler: r,
		// ReadTimeout covers the initial HTTP handshake.
		ReadTimeout: 15 * time.Second,
		// WriteTimeout MUST be 0 for WebSocket. Any positive value would
		// cause the stdlib to kill long-lived WebSocket connections.
		WriteTimeout: 0,
		IdleTimeout:  60 * time.Second,
	}

	// ── Graceful shutdown ────────────────────────────────────────────────────
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGTERM, syscall.SIGINT)

	go func() {
		slog.Info("server listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("server error", "err", err)
			os.Exit(1)
		}
	}()

	<-quit
	slog.Info("shutdown signal received, draining connections", "timeout", "15s")

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		slog.Error("shutdown error", "err", err)
	}
	slog.Info("server stopped cleanly")
}
