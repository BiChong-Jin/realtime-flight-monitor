package handlers

import (
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"realtime-flight-monitor/config"
)

const (
	writeWait  = 10 * time.Second
	pongWait   = 60 * time.Second
	pingPeriod = (pongWait * 9) / 10
	maxMsgSize = 512
)

// registerRequest carries a new client through the pendingRegister channel so
// that all map mutations happen exclusively inside Run() — no mutex needed.
type registerRequest struct {
	c    *client
	ip   string
	resp chan bool
}

// Hub maintains all active WebSocket connections and broadcasts messages.
// The clients and connsByIP maps are owned exclusively by the Run() goroutine;
// no other goroutine may read or write them.
type Hub struct {
	cfg             config.Config
	upgrader        websocket.Upgrader
	pendingRegister chan registerRequest
	unregister      chan *client
	broadcast       chan []byte
	eject           chan *client // slow-client ejection, signalled from Run()

	// Owned by Run() — no mutex needed for these
	clients   map[*client]struct{}
	connsByIP map[string]int

	// Read by other goroutines (health endpoint, log lines) — atomic
	clientCount atomic.Int64

	// Last broadcast payload sent to new connections immediately on join
	lastMsg []byte
}

type client struct {
	hub  *Hub
	conn *websocket.Conn
	send chan []byte
	ip   string
}

func NewHub(cfg config.Config) *Hub {
	// Build allowed-origin set for the upgrader's CheckOrigin.
	allowed := make(map[string]bool, len(cfg.AllowedOrigins))
	for _, o := range cfg.AllowedOrigins {
		allowed[strings.TrimSpace(o)] = true
	}

	h := &Hub{
		cfg:             cfg,
		pendingRegister: make(chan registerRequest),
		unregister:      make(chan *client),
		broadcast:       make(chan []byte, 4),
		eject:           make(chan *client, 64),
		clients:         make(map[*client]struct{}),
		connsByIP:       make(map[string]int),
	}

	h.upgrader = websocket.Upgrader{
		ReadBufferSize:  1024,
		WriteBufferSize: 8192,
		CheckOrigin: func(r *http.Request) bool {
			origin := r.Header.Get("Origin")
			if origin == "" {
				return true // non-browser clients (health checks, curl)
			}
			return allowed[origin]
		},
	}

	return h
}

// Run is the Hub's single-threaded event loop. It is the sole goroutine
// that touches clients and connsByIP — no mutex is required for those maps.
func (h *Hub) Run() {
	for {
		select {

		case req := <-h.pendingRegister:
			if h.connsByIP[req.ip] >= h.cfg.MaxConnsPerIP {
				slog.Warn("ws connection rejected: per-IP limit",
					"ip", req.ip, "limit", h.cfg.MaxConnsPerIP)
				req.resp <- false
				continue
			}
			if len(h.clients) >= h.cfg.MaxTotalConns {
				slog.Warn("ws connection rejected: total limit",
					"total", len(h.clients), "limit", h.cfg.MaxTotalConns)
				req.resp <- false
				continue
			}
			h.clients[req.c] = struct{}{}
			h.connsByIP[req.ip]++
			h.clientCount.Store(int64(len(h.clients)))
			req.resp <- true
			slog.Info("ws client connected", "ip", req.ip, "total", len(h.clients))

			// Send the last known flight snapshot immediately so the new
			// client sees data without waiting up to PollInterval seconds.
			if h.lastMsg != nil {
				select {
				case req.c.send <- h.lastMsg:
				default:
				}
			}

		case c := <-h.unregister:
			if _, ok := h.clients[c]; !ok {
				continue
			}
			delete(h.clients, c)
			close(c.send)
			h.decrementIP(c.ip)
			h.clientCount.Store(int64(len(h.clients)))
			slog.Info("ws client disconnected", "ip", c.ip, "total", len(h.clients))

		case c := <-h.eject:
			// Slow client: send channel was already closed by the broadcast loop.
			if _, ok := h.clients[c]; !ok {
				continue
			}
			delete(h.clients, c)
			h.decrementIP(c.ip)
			h.clientCount.Store(int64(len(h.clients)))
			slog.Warn("ws client ejected (slow consumer)", "ip", c.ip, "total", len(h.clients))

		case msg := <-h.broadcast:
			h.lastMsg = msg
			for c := range h.clients {
				select {
				case c.send <- msg:
				default:
					// Client's send buffer is full — close the channel and
					// schedule map cleanup via the eject channel so we don't
					// mutate the map while ranging over it.
					close(c.send)
					select {
					case h.eject <- c:
					default:
					}
				}
			}
		}
	}
}

func (h *Hub) decrementIP(ip string) {
	if h.connsByIP[ip] <= 1 {
		delete(h.connsByIP, ip)
	} else {
		h.connsByIP[ip]--
	}
}

// Broadcast serialises v to JSON and fans it out to all connected clients.
func (h *Hub) Broadcast(v interface{}) {
	data, err := json.Marshal(v)
	if err != nil {
		slog.Error("hub: marshal error", "err", err)
		return
	}
	h.broadcast <- data
}

// ClientCount returns the number of currently connected clients.
// Safe to call from any goroutine.
func (h *Hub) ClientCount() int {
	return int(h.clientCount.Load())
}

// ServeWS upgrades an HTTP request to WebSocket and registers the connection.
// The connection limit check is authoritative inside Run() via the
// pendingRegister channel — no race conditions.
func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request) {
	ip := realIP(r)

	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		slog.Error("ws upgrade error", "err", err, "ip", ip)
		return
	}

	c := &client{
		hub:  h,
		conn: conn,
		send: make(chan []byte, 16),
		ip:   ip,
	}

	// Ask Run() to authorise and register this connection.
	resp := make(chan bool, 1)
	h.pendingRegister <- registerRequest{c: c, ip: ip, resp: resp}

	if !<-resp {
		conn.WriteMessage(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "connection limit exceeded"),
		)
		conn.Close()
		return
	}

	go c.writePump()
	go c.readPump()
}

// realIP extracts the client's real IP address, accounting for proxies.
// Checks X-Real-IP (set by nginx), then X-Forwarded-For, then RemoteAddr.
func realIP(r *http.Request) string {
	if ip := r.Header.Get("X-Real-IP"); ip != "" {
		return strings.TrimSpace(ip)
	}
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		if idx := strings.IndexByte(fwd, ','); idx >= 0 {
			return strings.TrimSpace(fwd[:idx])
		}
		return strings.TrimSpace(fwd)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (c *client) writePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		c.conn.Close()
	}()
	for {
		select {
		case msg, ok := <-c.send:
			c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}

		case <-ticker.C:
			c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

func (c *client) readPump() {
	defer func() {
		c.hub.unregister <- c
		c.conn.Close()
	}()
	c.conn.SetReadLimit(maxMsgSize)
	c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		c.conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})
	for {
		if _, _, err := c.conn.ReadMessage(); err != nil {
			if websocket.IsUnexpectedCloseError(err,
				websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				slog.Debug("ws unexpected close", "ip", c.ip, "err", err)
			}
			break
		}
	}
}
