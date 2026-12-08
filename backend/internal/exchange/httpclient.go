package exchange

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

type httpClient struct {
	name        string
	baseURLs    []string
	active      int
	client      *http.Client
	minInterval time.Duration
	mu          sync.Mutex
	lastRequest time.Time
	log         *slog.Logger
}

func newHTTPClient(name string, baseURLs []string, minInterval, timeout time.Duration, log *slog.Logger) *httpClient {
	return &httpClient{
		name:        name,
		baseURLs:    baseURLs,
		client:      &http.Client{Timeout: timeout},
		minInterval: minInterval,
		log:         log.With("exchange", name),
	}
}

func (c *httpClient) getJSON(ctx context.Context, path string, query url.Values, out any) error {
	var lastErr error
	attempts := 4
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			delay := time.Duration(300*(1<<uint(attempt-1))) * time.Millisecond
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
			}
		}
		if err := c.waitRate(ctx); err != nil {
			return err
		}

		base := c.baseURLs[c.active%len(c.baseURLs)]
		endpoint := base + path
		if len(query) > 0 {
			endpoint += "?" + query.Encode()
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", "SignalPlatform/1.0")
		req.Header.Set("Accept", "application/json")

		resp, err := c.client.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("%s request failed: %w", c.name, err)
			c.log.Warn("exchange request failed", "attempt", attempt+1, "error", err)
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}

		if resp.StatusCode == http.StatusOK {
			if out == nil {
				return nil
			}
			if err := json.Unmarshal(body, out); err != nil {
				return fmt.Errorf("%s decode response: %w", c.name, err)
			}
			return nil
		}

		bodyText := strings.TrimSpace(string(body))
		if len(bodyText) > 500 {
			bodyText = bodyText[:500]
		}
		lastErr = fmt.Errorf("%s returned HTTP %d: %s", c.name, resp.StatusCode, bodyText)

		// Some regions receive 451/403 from api.binance.com. Rotate to the next
		// configured public endpoint before retrying.
		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnavailableForLegalReasons {
			if len(c.baseURLs) > 1 {
				c.active = (c.active + 1) % len(c.baseURLs)
				c.log.Warn("exchange endpoint blocked, rotating", "status", resp.StatusCode, "next", c.baseURLs[c.active])
			}
		}
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusTeapot {
			retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"))
			if retryAfter > 0 {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(retryAfter):
				}
			}
			c.log.Warn("exchange rate limited", "status", resp.StatusCode, "retry_after", retryAfter)
			continue
		}
		if resp.StatusCode >= 500 {
			continue
		}
		return lastErr
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("%s request failed", c.name)
	}
	return lastErr
}

func (c *httpClient) waitRate(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.minInterval <= 0 || c.lastRequest.IsZero() {
		c.lastRequest = time.Now()
		return nil
	}
	wait := c.minInterval - time.Since(c.lastRequest)
	if wait > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
	c.lastRequest = time.Now()
	return nil
}

func parseRetryAfter(v string) time.Duration {
	if v == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
		return time.Duration(seconds) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		d := time.Until(t)
		if d > 0 {
			return d
		}
	}
	return 0
}

func parseFloat(v any) float64 {
	switch x := v.(type) {
	case string:
		f, _ := strconv.ParseFloat(x, 64)
		return f
	case float64:
		return x
	case json.Number:
		f, _ := x.Float64()
		return f
	}
	return math.NaN()
}

func parseInt64(v any) int64 {
	switch x := v.(type) {
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	case float64:
		return int64(x)
	case json.Number:
		n, _ := x.Int64()
		return n
	}
	return 0
}

func msToTime(ms int64) time.Time {
	return time.UnixMilli(ms).UTC()
}

func normalizeInterval(tf string) (string, error) {
	switch tf {
	case "1m", "5m", "15m":
		return tf, nil
	default:
		return "", fmt.Errorf("unsupported timeframe %q", tf)
	}
}
