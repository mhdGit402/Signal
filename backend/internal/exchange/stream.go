package exchange

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/signal-platform/backend/internal/domain"
)

// MarketEvent is pushed by a streaming adapter. A price event carries the
// latest traded price; a kline event carries a candle (which may be incomplete).
type MarketEvent struct {
	Kind         string         `json:"kind"`
	Exchange     string         `json:"exchange"`
	Symbol       string         `json:"symbol"`
	Timeframe    string         `json:"timeframe,omitempty"`
	Price        float64        `json:"price,omitempty"`
	Change24hPct float64        `json:"change24hPct,omitempty"`
	High24h      float64        `json:"high24h,omitempty"`
	Low24h       float64        `json:"low24h,omitempty"`
	Volume24h    float64        `json:"volume24h,omitempty"`
	EventTime    time.Time      `json:"eventTime"`
	Candle       *domain.Candle `json:"candle,omitempty"`
}

// StreamAdapter is implemented by adapters that can maintain a persistent
// exchange WebSocket subscription. Stream blocks until the context is cancelled
// or the connection fails; reconnect/backoff is owned by the caller so the
// connection status can be observed and recovered centrally.
type StreamAdapter interface {
	Adapter
	Stream(ctx context.Context, symbol string, timeframes []string, emit func(MarketEvent)) error
}

type wsDialer struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

func dialStream(ctx context.Context, endpoint string, headers http.Header) (*websocket.Conn, error) {
	dialer := websocket.Dialer{
		HandshakeTimeout: 15 * time.Second,
		Proxy:            http.ProxyFromEnvironment,
	}
	conn, _, err := dialer.DialContext(ctx, endpoint, headers)
	if err != nil {
		return nil, fmt.Errorf("websocket dial %s: %w", endpoint, err)
	}
	conn.SetReadLimit(8 << 20)
	return conn, nil
}

// serveStream reads messages until the connection fails. pingJSON, when set, is
// sent as an application-level ping every 20 seconds (required by Bybit/OKX).
func serveStream(ctx context.Context, conn *websocket.Conn, pingJSON []byte, onMessage func([]byte)) error {
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
		case <-done:
		}
		_ = conn.Close()
	}()

	go func() {
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if pingJSON != nil {
					if err := conn.WriteMessage(websocket.TextMessage, pingJSON); err != nil {
						return
					}
				} else if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
					return
				}
			}
		}
	}()

	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		onMessage(raw)
	}
}

func writeJSON(conn *websocket.Conn, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return conn.WriteMessage(websocket.TextMessage, raw)
}

func wsEndpoint(base, path string, query map[string]string) string {
	base = strings.TrimRight(base, "/")
	endpoint := base + path
	if len(query) == 0 {
		return endpoint
	}
	parts := make([]string, 0, len(query))
	for k, v := range query {
		parts = append(parts, url.QueryEscape(k)+"="+url.QueryEscape(v))
	}
	return endpoint + "?" + strings.Join(parts, "&")
}
