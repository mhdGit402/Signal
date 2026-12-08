package exchange

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/signal-platform/backend/internal/domain"
)

type OKX struct {
	client *httpClient
	wsBase string
	log    *slog.Logger

	tickerMu   sync.Mutex
	tickerAt   time.Time
	tickerData map[string]domain.Ticker
}

func NewOKX(baseURL, wsURL string, timeout time.Duration, log *slog.Logger) *OKX {
	if wsURL == "" {
		wsURL = "wss://ws.okx.com:8443/ws/v5/public"
	}
	return &OKX{
		client:     newHTTPClient("okx", []string{baseURL}, 150*time.Millisecond, timeout, log),
		wsBase:     wsURL,
		log:        log.With("exchange", "okx"),
		tickerData: map[string]domain.Ticker{},
	}
}

func (o *OKX) Code() string  { return "okx" }
func (o *OKX) Name() string  { return "OKX" }
func (o *OKX) MaxLimit() int { return 300 }

func okxInstrument(symbol string) string {
	quotes := []string{"USDT", "USDC", "USD", "BTC", "ETH"}
	for _, quote := range quotes {
		if strings.HasSuffix(symbol, quote) && len(symbol) > len(quote) {
			return strings.TrimSuffix(symbol, quote) + "-" + quote
		}
	}
	return symbol
}

func (o *OKX) FetchCandles(ctx context.Context, symbol, timeframe string, start, end time.Time, limit int) ([]domain.Candle, error) {
	if _, err := normalizeInterval(timeframe); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 300 {
		limit = 300
	}
	q := url.Values{}
	q.Set("instId", okxInstrument(symbol))
	q.Set("bar", timeframe)
	q.Set("limit", strconv.Itoa(limit))
	if !end.IsZero() {
		// OKX "after" returns records earlier than the given timestamp.
		q.Set("after", strconv.FormatInt(end.UnixMilli(), 10))
	}

	var resp struct {
		Code string     `json:"code"`
		Msg  string     `json:"msg"`
		Data [][]string `json:"data"`
	}
	if err := o.client.getJSON(ctx, "/api/v5/market/candles", q, &resp); err != nil {
		return nil, err
	}
	if resp.Code != "0" {
		return nil, fmt.Errorf("okx candle error %s: %s", resp.Code, resp.Msg)
	}

	duration, _ := domain.TimeframeDuration(timeframe)
	now := time.Now().UTC()
	out := make([]domain.Candle, 0, len(resp.Data))
	for _, row := range resp.Data {
		if len(row) < 9 {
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
		closed := row[8] == "1" && !closeTime.After(now)
		out = append(out, domain.Candle{
			Exchange:  "okx",
			Symbol:    symbol,
			Timeframe: timeframe,
			OpenTime:  openTime,
			CloseTime: closeTime,
			Open:      parseFloat(row[1]),
			High:      parseFloat(row[2]),
			Low:       parseFloat(row[3]),
			Close:     parseFloat(row[4]),
			Volume:    parseFloat(row[5]),
			Closed:    closed,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].OpenTime.Before(out[j].OpenTime) })
	return out, nil
}

func (o *OKX) FetchTicker(ctx context.Context, symbol string) (domain.Ticker, error) {
	o.tickerMu.Lock()
	if time.Since(o.tickerAt) < 10*time.Second {
		if t, ok := o.tickerData[symbol]; ok {
			o.tickerMu.Unlock()
			return t, nil
		}
	}
	o.tickerMu.Unlock()

	q := url.Values{}
	q.Set("instId", okxInstrument(symbol))
	var resp struct {
		Code string `json:"code"`
		Msg  string `json:"msg"`
		Data []struct {
			Last    string `json:"last"`
			Open24h string `json:"open24h"`
			High24h string `json:"high24h"`
			Low24h  string `json:"low24h"`
			Vol24h  string `json:"vol24h"`
			Ts      string `json:"ts"`
		} `json:"data"`
	}
	if err := o.client.getJSON(ctx, "/api/v5/market/ticker", q, &resp); err != nil {
		return domain.Ticker{}, err
	}
	if resp.Code != "0" {
		return domain.Ticker{}, fmt.Errorf("okx ticker error %s: %s", resp.Code, resp.Msg)
	}
	if len(resp.Data) == 0 {
		return domain.Ticker{}, fmt.Errorf("okx ticker empty for %s", symbol)
	}
	item := resp.Data[0]
	last := parseStringFloat(item.Last)
	open24 := parseStringFloat(item.Open24h)
	change := 0.0
	if open24 > 0 {
		change = (last - open24) / open24 * 100
	}
	t := domain.Ticker{
		Exchange:     "okx",
		Symbol:       symbol,
		Price:        last,
		Change24hPct: change,
		High24h:      parseStringFloat(item.High24h),
		Low24h:       parseStringFloat(item.Low24h),
		Volume24h:    parseStringFloat(item.Vol24h),
		Time:         time.Now().UTC(),
	}
	if ts := parseInt64(item.Ts); ts > 0 {
		t.Time = msToTime(ts)
	}
	o.tickerMu.Lock()
	o.tickerAt = time.Now()
	o.tickerData[symbol] = t
	o.tickerMu.Unlock()
	return t, nil
}
