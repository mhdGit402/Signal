package exchange

import (
	"context"
	"log/slog"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/signal-platform/backend/internal/domain"
)

type Binance struct {
	client *httpClient
	wsBase string
	log    *slog.Logger

	tickerMu   sync.Mutex
	tickerAt   time.Time
	tickerData map[string]domain.Ticker
}

func NewBinance(baseURL, wsURL string, timeout time.Duration, log *slog.Logger) *Binance {
	baseURLs := []string{baseURL}
	if baseURL == "https://api.binance.com" {
		baseURLs = append(baseURLs, "https://data-api.binance.vision", "https://api1.binance.com")
	}
	if wsURL == "" {
		wsURL = "wss://stream.binance.com:9443"
	}
	return &Binance{
		client:     newHTTPClient("binance", baseURLs, 120*time.Millisecond, timeout, log),
		wsBase:     wsURL,
		log:        log.With("exchange", "binance"),
		tickerData: map[string]domain.Ticker{},
	}
}

func (b *Binance) Code() string  { return "binance" }
func (b *Binance) Name() string  { return "Binance" }
func (b *Binance) MaxLimit() int { return 1000 }

func (b *Binance) FetchCandles(ctx context.Context, symbol, timeframe string, start, end time.Time, limit int) ([]domain.Candle, error) {
	interval, err := normalizeInterval(timeframe)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 1000 {
		limit = 1000
	}
	q := url.Values{}
	q.Set("symbol", symbol)
	q.Set("interval", interval)
	q.Set("limit", strconv.Itoa(limit))
	if !end.IsZero() {
		q.Set("endTime", strconv.FormatInt(end.UnixMilli(), 10))
	}
	var raw [][]any
	if err := b.client.getJSON(ctx, "/api/v3/klines", q, &raw); err != nil {
		return nil, err
	}
	duration, _ := domain.TimeframeDuration(timeframe)
	now := time.Now().UTC()
	out := make([]domain.Candle, 0, len(raw))
	for _, row := range raw {
		if len(row) < 6 {
			continue
		}
		openTime := msToTime(parseInt64(row[0]))
		if !end.IsZero() && openTime.After(end) {
			continue
		}
		if !start.IsZero() && openTime.Before(start) {
			continue
		}
		closeTime := openTime.Add(duration)
		out = append(out, domain.Candle{
			Exchange:  "binance",
			Symbol:    symbol,
			Timeframe: timeframe,
			OpenTime:  openTime,
			CloseTime: closeTime,
			Open:      parseFloat(row[1]),
			High:      parseFloat(row[2]),
			Low:       parseFloat(row[3]),
			Close:     parseFloat(row[4]),
			Volume:    parseFloat(row[5]),
			Closed:    !closeTime.After(now),
		})
	}
	return out, nil
}

func (b *Binance) FetchTicker(ctx context.Context, symbol string) (domain.Ticker, error) {
	b.tickerMu.Lock()
	if time.Since(b.tickerAt) < 10*time.Second {
		if t, ok := b.tickerData[symbol]; ok {
			b.tickerMu.Unlock()
			return t, nil
		}
	}
	b.tickerMu.Unlock()

	q := url.Values{}
	q.Set("symbol", symbol)
	var raw struct {
		LastPrice      string `json:"lastPrice"`
		PriceChangePct string `json:"priceChangePercent"`
		HighPrice      string `json:"highPrice"`
		LowPrice       string `json:"lowPrice"`
		Volume         string `json:"volume"`
		CloseTime      int64  `json:"closeTime"`
	}
	if err := b.client.getJSON(ctx, "/api/v3/ticker/24hr", q, &raw); err != nil {
		return domain.Ticker{}, err
	}
	price := parseStringFloat(raw.LastPrice)
	if price <= 0 {
		// Lightweight fallback if the 24h endpoint is temporarily unavailable
		// or rate limited.
		var px struct {
			Price string `json:"price"`
		}
		if err := b.client.getJSON(ctx, "/api/v3/ticker/price", q, &px); err != nil {
			return domain.Ticker{}, err
		}
		price = parseStringFloat(px.Price)
	}
	t := domain.Ticker{
		Exchange:     "binance",
		Symbol:       symbol,
		Price:        price,
		Change24hPct: parseStringFloat(raw.PriceChangePct),
		High24h:      parseStringFloat(raw.HighPrice),
		Low24h:       parseStringFloat(raw.LowPrice),
		Volume24h:    parseStringFloat(raw.Volume),
		Time:         time.Now().UTC(),
	}
	if raw.CloseTime > 0 {
		t.Time = msToTime(raw.CloseTime)
	}
	b.tickerMu.Lock()
	b.tickerAt = time.Now()
	b.tickerData[symbol] = t
	b.tickerMu.Unlock()
	return t, nil
}

func parseStringFloat(v string) float64 {
	f, _ := strconv.ParseFloat(v, 64)
	return f
}
