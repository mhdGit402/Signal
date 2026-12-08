package ws

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type Envelope struct {
	Type      string    `json:"type"`
	Exchange  string    `json:"exchange,omitempty"`
	Symbol    string    `json:"symbol,omitempty"`
	Timeframe string    `json:"timeframe,omitempty"`
	Data      any       `json:"data,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

func NewEnvelope(eventType, exchange, symbol, timeframe string, data any) Envelope {
	return Envelope{
		Type:      eventType,
		Exchange:  exchange,
		Symbol:    symbol,
		Timeframe: timeframe,
		Data:      data,
		Timestamp: time.Now().UTC(),
	}
}

type filter struct {
	exchange  string
	symbol    string
	timeframe string
}

func (f filter) matches(env Envelope) bool {
	if f.exchange != "" && env.Exchange != "" && f.exchange != env.Exchange {
		return false
	}
	if f.symbol != "" && env.Symbol != "" && f.symbol != env.Symbol {
		return false
	}
	if f.timeframe != "" && env.Timeframe != "" && f.timeframe != env.Timeframe {
		return false
	}
	return true
}

type client struct {
	conn    *websocket.Conn
	send    chan []byte
	filter  filter
	once    sync.Once
	closeCh chan struct{}
}

type Hub struct {
	log     *slog.Logger
	mu      sync.RWMutex
	clients map[*client]struct{}
	initial func(exchange, symbol, timeframe string) []Envelope
}

func NewHub(log *slog.Logger) *Hub {
	return &Hub{log: log, clients: map[*client]struct{}{}}
}

func (h *Hub) SetInitialSnapshot(fn func(exchange, symbol, timeframe string) []Envelope) {
	h.mu.Lock()
	h.initial = fn
	h.mu.Unlock()
}

func (h *Hub) Publish(env Envelope) {
	raw, err := json.Marshal(env)
	if err != nil {
		h.log.Warn("websocket marshal failed", "error", err)
		return
	}
	h.mu.RLock()
	clients := make([]*client, 0, len(h.clients))
	for c := range h.clients {
		if c.filter.matches(env) {
			clients = append(clients, c)
		}
	}
	h.mu.RUnlock()

	for _, c := range clients {
		select {
		case c.send <- raw:
		default:
			// Drop slow clients rather than blocking the live pipeline.
		}
	}
}

var upgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		h.log.Warn("websocket upgrade failed", "error", err)
		return
	}
	f := filter{
		exchange:  r.URL.Query().Get("exchange"),
		symbol:    r.URL.Query().Get("symbol"),
		timeframe: r.URL.Query().Get("timeframe"),
	}
	c := &client{conn: conn, send: make(chan []byte, 128), filter: f, closeCh: make(chan struct{})}

	h.mu.Lock()
	h.clients[c] = struct{}{}
	initial := h.initial
	h.mu.Unlock()

	go h.writePump(c)

	if initial != nil {
		for _, env := range initial(f.exchange, f.symbol, f.timeframe) {
			raw, err := json.Marshal(env)
			if err != nil {
				continue
			}
			select {
			case c.send <- raw:
			default:
			}
		}
	}

	h.readPump(c)

	h.mu.Lock()
	delete(h.clients, c)
	h.mu.Unlock()
	c.close()
	_ = conn.Close()
}

func (h *Hub) readPump(c *client) {
	defer func() { _ = c.conn.Close() }()
	c.conn.SetReadLimit(16 * 1024)
	_ = c.conn.SetReadDeadline(time.Now().Add(70 * time.Second))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(70 * time.Second))
	})
	for {
		if _, _, err := c.conn.ReadMessage(); err != nil {
			return
		}
	}
}

func (h *Hub) writePump(c *client) {
	ticker := time.NewTicker(25 * time.Second)
	defer func() {
		ticker.Stop()
		_ = c.conn.Close()
	}()
	for {
		select {
		case raw, ok := <-c.send:
			if !ok {
				return
			}
			_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.conn.WriteMessage(websocket.TextMessage, raw); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		case <-c.closeCh:
			return
		}
	}
}

func (c *client) close() {
	c.once.Do(func() {
		close(c.closeCh)
	})
}

func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		c.close()
		_ = c.conn.Close()
	}
	h.clients = map[*client]struct{}{}
}
