package exchange

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/signal-platform/backend/internal/domain"
)

type Bybit struct {
	client *httpClient
	wsBase string
	log    *slog.Logger

	tickerMu   sync.Mutex
	tickerAt   time.Time
	tickerData map[string]domain.Ticker
}

func NewBybit(baseURL, wsURL string, timeout time.Duration, log *slog.Logger) *Bybit {
	if wsURL == "" {
		wsURL = "wss://stream.bybit.com/v5/public/spot"
	}
	return &Bybit{
		client:     newHTTPClient("bybit", []string{baseURL}, 120*time.Millisecond, timeout, log),
		wsBase:     wsURL,
		log:        log.With("exchange", "bybit"),
		tickerData: map[string]domain.Ticker{},
	}
}

func (b *Bybit) Code() string  { return "bybit" }
func (b *Bybit) Name() string  { return "Bybit" }
func (b *Bybit) MaxLimit() int { return 1000 }

func (b *Bybit) FetchCandles(ctx context.Context, symbol, timeframe string, start, end time.Time, limit int) ([]domain.Candle, error) {
	interval := ""
	switch timeframe {
	case "1m":
		interval = "1"
	case "5m":
		interval = "5"
	case "15m":
		interval = "15"
	default:
		return nil, fmt.Errorf("unsupported timeframe %q", timeframe)
	}
	if limit <= 0 || limit > 1000 {
		limit = 1000
	}
	q := url.Values{}
	q.Set("category", "spot")
	q.Set("symbol", symbol)
	q.Set("interval", interval)
	q.Set("limit", strconv.Itoa(limit))
	if !end.IsZero() {
		q.Set("end", strconv.FormatInt(end.UnixMilli(), 10))
	}

	var resp struct {
		RetCode int    `json:"retCode"`
		RetMsg  string `json:"retMsg"`
		Result  struct {
			List [][]string `json:"list"`
		} `json:"result"`
	}
	if err := b.client.getJSON(ctx, "/v5/market/kline", q, &resp); err != nil {
		return nil, err
	}
	if resp.RetCode != 0 {
		return nil, fmt.Errorf("bybit kline error %d: %s", resp.RetCode, resp.RetMsg)
	}

	duration, _ := domain.TimeframeDuration(timeframe)
	now := time.Now().UTC()
	out := make([]domain.Candle, 0, len(resp.Result.List))
	for _, row := range resp.Result.List {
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
			Exchange:  "bybit",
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
	sort.Slice(out, func(i, j int) bool { return out[i].OpenTime.Before(out[j].OpenTime) })
	return out, nil
}

func (b *Bybit) FetchTicker(ctx context.Context, symbol string) (domain.Ticker, error) {
	b.tickerMu.Lock()
	if time.Since(b.tickerAt) < 10*time.Second {
		if t, ok := b.tickerData[symbol]; ok {
			b.tickerMu.Unlock()
			return t, nil
		}
	}
	b.tickerMu.Unlock()

	q := url.Values{}
	q.Set("category", "spot")
	q.Set("symbol", symbol)
	var resp struct {
		RetCode int    `json:"retCode"`
		RetMsg  string `json:"retMsg"`
		Result  struct {
			List []struct {
				LastPrice    string `json:"lastPrice"`
				Price24hPct  string `json:"price24hPcnt"`
				HighPrice24h string `json:"highPrice24h"`
				LowPrice24h  string `json:"lowPrice24h"`
				Volume24h    string `json:"volume24h"`
				Time         int64  `json:"time"`
			} `json:"list"`
		} `json:"result"`
	}
	if err := b.client.getJSON(ctx, "/v5/market/tickers", q, &resp); err != nil {
		return domain.Ticker{}, err
	}
	if resp.RetCode != 0 {
		return domain.Ticker{}, fmt.Errorf("bybit ticker error %d: %s", resp.RetCode, resp.RetMsg)
	}
	if len(resp.Result.List) == 0 {
		return domain.Ticker{}, fmt.Errorf("bybit ticker empty for %s", symbol)
	}
	item := resp.Result.List[0]
	t := domain.Ticker{
		Exchange:     "bybit",
		Symbol:       symbol,
		Price:        parseStringFloat(item.LastPrice),
		Change24hPct: parseStringFloat(item.Price24hPct) * 100,
		High24h:      parseStringFloat(item.HighPrice24h),
		Low24h:       parseStringFloat(item.LowPrice24h),
		Volume24h:    parseStringFloat(item.Volume24h),
		Time:         time.Now().UTC(),
	}
	if item.Time > 0 {
		t.Time = msToTime(item.Time)
	}
	b.tickerMu.Lock()
	b.tickerAt = time.Now()
	b.tickerData[symbol] = t
	b.tickerMu.Unlock()
	return t, nil
}
