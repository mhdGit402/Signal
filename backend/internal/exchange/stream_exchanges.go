package exchange

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/signal-platform/backend/internal/domain"
)

// --- Binance ---------------------------------------------------------------

func (b *Binance) Stream(ctx context.Context, symbol string, timeframes []string, emit func(MarketEvent)) error {
	lower := strings.ToLower(symbol)
	streams := []string{lower + "@trade"}
	for _, tf := range timeframes {
		interval, err := normalizeInterval(tf)
		if err != nil {
			continue
		}
		streams = append(streams, lower+"@kline_"+interval)
	}
	endpoint := wsEndpoint(b.wsBase, "/stream", map[string]string{"streams": strings.Join(streams, "/")})
	conn, err := dialStream(ctx, endpoint, nil)
	if err != nil {
		return err
	}
	defer conn.Close()

	return serveStream(ctx, conn, nil, func(raw []byte) {
		var msg struct {
			Stream string          `json:"stream"`
			Data   json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(raw, &msg); err != nil {
			return
		}
		if strings.Contains(msg.Stream, "@trade") {
			var trade struct {
				Price float64 `json:"p,string"`
				Time  int64   `json:"T"`
			}
			if err := json.Unmarshal(msg.Data, &trade); err != nil || trade.Price <= 0 {
				return
			}
			emit(MarketEvent{
				Kind: "price", Exchange: "binance", Symbol: symbol, Price: trade.Price,
				EventTime: msToTime(trade.Time),
			})
			return
		}
		if strings.Contains(msg.Stream, "@kline_") {
			// Combined-stream frames wrap the kline event directly in `data`; the
			// event itself is not wrapped in another `data` object.
			var payload struct {
				Symbol string `json:"s"`
				Kline  struct {
					Interval  string  `json:"i"`
					OpenTime  int64   `json:"t"`
					CloseTime int64   `json:"T"`
					Open      float64 `json:"o,string"`
					High      float64 `json:"h,string"`
					Low       float64 `json:"l,string"`
					Close     float64 `json:"c,string"`
					Volume    float64 `json:"v,string"`
					Closed    bool    `json:"x"`
				} `json:"k"`
			}
			if err := json.Unmarshal(msg.Data, &payload); err != nil {
				return
			}
			k := payload.Kline
			timeframe := k.Interval
			if timeframe == "" {
				timeframe = timeframeFromBinanceStream(msg.Stream)
			}
			openTime := msToTime(k.OpenTime)
			candle := domain.Candle{
				Exchange: "binance", Symbol: symbol, Timeframe: timeframe,
				OpenTime: openTime, CloseTime: msToTime(k.CloseTime),
				Open: k.Open, High: k.High, Low: k.Low, Close: k.Close, Volume: k.Volume, Closed: k.Closed,
			}
			// A candle event is timestamped by its open time for price ordering.
			// The close time of a still-open candle lies in the future and would
			// otherwise reject every newer trade as out-of-order.
			emit(MarketEvent{
				Kind: "kline", Exchange: "binance", Symbol: symbol, Timeframe: candle.Timeframe,
				Price: k.Close, EventTime: openTime, Candle: &candle,
			})
		}
	})
}

func timeframeFromBinanceStream(stream string) string {
	if i := strings.Index(stream, "@kline_"); i >= 0 {
		return stream[i+len("@kline_"):]
	}
	return ""
}

// --- Bybit -----------------------------------------------------------------

func bybitInterval(timeframe string) (string, bool) {
	switch timeframe {
	case "1m":
		return "1", true
	case "5m":
		return "5", true
	case "15m":
		return "15", true
	}
	return "", false
}

func (b *Bybit) Stream(ctx context.Context, symbol string, timeframes []string, emit func(MarketEvent)) error {
	args := []string{"publicTrade." + symbol}
	for _, tf := range timeframes {
		interval, ok := bybitInterval(tf)
		if ok {
			args = append(args, "kline."+interval+"."+symbol)
		}
	}
	conn, err := dialStream(ctx, b.wsBase, nil)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := writeJSON(conn, map[string]any{"op": "subscribe", "args": args}); err != nil {
		return err
	}
	ping, _ := json.Marshal(map[string]any{"op": "ping"})

	return serveStream(ctx, conn, ping, func(raw []byte) {
		var msg struct {
			Topic string          `json:"topic"`
			Data  json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(raw, &msg); err != nil {
			return
		}
		switch {
		case strings.HasPrefix(msg.Topic, "publicTrade."):
			var trades []struct {
				Price float64 `json:"p,string"`
				Time  int64   `json:"T"`
			}
			if err := json.Unmarshal(msg.Data, &trades); err != nil {
				return
			}
			for _, t := range trades {
				if t.Price <= 0 {
					continue
				}
				emit(MarketEvent{
					Kind: "price", Exchange: "bybit", Symbol: symbol, Price: t.Price,
					EventTime: msToTime(t.Time),
				})
			}
		case strings.HasPrefix(msg.Topic, "kline."):
			var rows []struct {
				Start    int64   `json:"start"`
				End      int64   `json:"end"`
				Open     float64 `json:"open,string"`
				High     float64 `json:"high,string"`
				Low      float64 `json:"low,string"`
				Close    float64 `json:"close,string"`
				Volume   float64 `json:"volume,string"`
				Confirm  bool    `json:"confirm"`
				Interval string  `json:"interval"`
			}
			if err := json.Unmarshal(msg.Data, &rows); err != nil {
				return
			}
			for _, row := range rows {
				timeframe := bybitTimeframe(row.Interval)
				if timeframe == "" {
					continue
				}
				openTime := msToTime(row.Start)
				candle := domain.Candle{
					Exchange: "bybit", Symbol: symbol, Timeframe: timeframe,
					OpenTime: openTime, CloseTime: msToTime(row.End),
					Open: row.Open, High: row.High, Low: row.Low, Close: row.Close,
					Volume: row.Volume, Closed: row.Confirm,
				}
				emit(MarketEvent{
					Kind: "kline", Exchange: "bybit", Symbol: symbol, Timeframe: timeframe,
					Price: row.Close, EventTime: openTime, Candle: &candle,
				})
			}
		}
	})
}

func bybitTimeframe(interval string) string {
	switch interval {
	case "1":
		return "1m"
	case "5":
		return "5m"
	case "15":
		return "15m"
	}
	return ""
}

// --- OKX -------------------------------------------------------------------

func (o *OKX) Stream(ctx context.Context, symbol string, timeframes []string, emit func(MarketEvent)) error {
	instID := okxInstrument(symbol)
	subs := []map[string]string{{"channel": "trades", "instId": instID}}
	for _, tf := range timeframes {
		if _, err := normalizeInterval(tf); err != nil {
			continue
		}
		subs = append(subs, map[string]string{"channel": "candle" + tf, "instId": instID})
	}
	conn, err := dialStream(ctx, o.wsBase, nil)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := writeJSON(conn, map[string]any{"op": "subscribe", "args": subs}); err != nil {
		return err
	}
	ping, _ := json.Marshal(map[string]any{"op": "ping"})

	return serveStream(ctx, conn, ping, func(raw []byte) {
		var msg struct {
			Arg struct {
				Channel string `json:"channel"`
				InstID  string `json:"instId"`
			} `json:"arg"`
			Data [][]string `json:"data"`
		}
		if err := json.Unmarshal(raw, &msg); err != nil {
			return
		}
		switch {
		case msg.Arg.Channel == "trades":
			// OKX trade rows are [instId, tradeId, price, size, side, timestamp, ...].
			for _, row := range msg.Data {
				if len(row) < 6 {
					continue
				}
				price := parseStringFloat(row[2])
				if price <= 0 {
					continue
				}
				emit(MarketEvent{
					Kind: "price", Exchange: "okx", Symbol: symbol, Price: price,
					EventTime: msToTime(parseInt64(row[5])),
				})
			}
		case strings.HasPrefix(msg.Arg.Channel, "candle"):
			timeframe := strings.TrimPrefix(msg.Arg.Channel, "candle")
			if _, err := normalizeInterval(timeframe); err != nil {
				return
			}
			duration, _ := domain.TimeframeDuration(timeframe)
			for _, row := range msg.Data {
				if len(row) < 6 {
					continue
				}
				openTime := msToTime(parseInt64(row[0]))
				closed := len(row) > 8 && row[8] == "1" && !openTime.Add(duration).After(time.Now().UTC())
				candle := domain.Candle{
					Exchange: "okx", Symbol: symbol, Timeframe: timeframe,
					OpenTime: openTime, CloseTime: openTime.Add(duration),
					Open: parseFloat(row[1]), High: parseFloat(row[2]), Low: parseFloat(row[3]),
					Close: parseFloat(row[4]), Volume: parseFloat(row[5]), Closed: closed,
				}
				emit(MarketEvent{
					Kind: "kline", Exchange: "okx", Symbol: symbol, Timeframe: timeframe,
					Price: candle.Close, EventTime: openTime, Candle: &candle,
				})
			}
		}
	})
}

var _ StreamAdapter = (*Binance)(nil)
var _ StreamAdapter = (*Bybit)(nil)
var _ StreamAdapter = (*OKX)(nil)
