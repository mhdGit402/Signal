package exchange

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/signal-platform/backend/internal/domain"
)

// Adapter is the unified market-data interface consumed by the algorithm,
// backtester and live worker. Exchange-specific request/response handling stays
// inside each adapter.
type Adapter interface {
	Code() string
	Name() string
	MaxLimit() int
	// FetchCandles returns up to limit candles with open time at or before end,
	// filtered to >= start when start is non-zero, sorted ascending. The current,
	// incomplete candle may be included with Closed=false.
	FetchCandles(ctx context.Context, symbol, timeframe string, start, end time.Time, limit int) ([]domain.Candle, error)
	FetchTicker(ctx context.Context, symbol string) (domain.Ticker, error)
}

type Registry struct {
	adapters map[string]Adapter
	order    []string
}

func NewRegistry(adapters ...Adapter) *Registry {
	r := &Registry{adapters: map[string]Adapter{}}
	for _, a := range adapters {
		if a == nil {
			continue
		}
		r.adapters[a.Code()] = a
		r.order = append(r.order, a.Code())
	}
	return r
}

func (r *Registry) Get(code string) (Adapter, bool) {
	a, ok := r.adapters[code]
	return a, ok
}

func (r *Registry) Codes() []string {
	out := make([]string, len(r.order))
	copy(out, r.order)
	return out
}

func (r *Registry) List() []Adapter {
	out := make([]Adapter, 0, len(r.order))
	for _, code := range r.order {
		out = append(out, r.adapters[code])
	}
	return out
}

// FetchRange pages backwards through the adapter and returns a deduplicated,
// ascending range. Paging backwards works naturally for all three public APIs.
func FetchRange(ctx context.Context, a Adapter, symbol, timeframe string, start, end time.Time, maxCandles int) ([]domain.Candle, error) {
	if end.IsZero() {
		end = time.Now().UTC()
	}
	if maxCandles <= 0 {
		maxCandles = 150000
	}
	pageSize := a.MaxLimit()
	if pageSize <= 0 {
		pageSize = 500
	}
	// For a bounded incremental range, ask for only as many candles as the
	// range can contain. This keeps live polling cheap.
	fetchLimit := pageSize
	if !start.IsZero() {
		if d, err := domain.TimeframeDuration(timeframe); err == nil && d > 0 {
			expected := int(end.Sub(start)/d) + 8
			if expected < 20 {
				expected = 20
			}
			if expected < fetchLimit {
				fetchLimit = expected
			}
		}
	}

	cursorEnd := end
	seen := map[int64]struct{}{}
	var collected []domain.Candle

	for {
		page, err := a.FetchCandles(ctx, symbol, timeframe, time.Time{}, cursorEnd, fetchLimit)
		if err != nil {
			return nil, err
		}
		if len(page) == 0 {
			break
		}
		for _, c := range page {
			if c.OpenTime.After(end) {
				continue
			}
			if !start.IsZero() && c.OpenTime.Before(start) {
				continue
			}
			key := c.OpenTime.UnixMilli()
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			collected = append(collected, c)
			if len(collected) > maxCandles {
				return nil, fmt.Errorf("requested range contains more than %d candles; narrow the date range or use a larger timeframe", maxCandles)
			}
		}
		oldest := page[0].OpenTime
		for _, c := range page[1:] {
			if c.OpenTime.Before(oldest) {
				oldest = c.OpenTime
			}
		}
		if len(page) < fetchLimit {
			break
		}
		if !start.IsZero() && !oldest.After(start) {
			break
		}
		nextEnd := oldest.Add(-time.Millisecond)
		if !nextEnd.Before(cursorEnd) {
			break
		}
		cursorEnd = nextEnd
	}

	sort.Slice(collected, func(i, j int) bool { return collected[i].OpenTime.Before(collected[j].OpenTime) })
	return collected, nil
}

func FetchClosedRange(ctx context.Context, a Adapter, symbol, timeframe string, start, end time.Time, maxCandles int) ([]domain.Candle, error) {
	candles, err := FetchRange(ctx, a, symbol, timeframe, start, end, maxCandles)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Candle, 0, len(candles))
	for _, c := range candles {
		if c.Closed {
			out = append(out, c)
		}
	}
	return out, nil
}

func FetchRecent(ctx context.Context, a Adapter, symbol, timeframe string, limit int) ([]domain.Candle, error) {
	if limit <= 0 {
		limit = 600
	}
	if limit > a.MaxLimit() {
		limit = a.MaxLimit()
	}
	end := time.Now().UTC().Add(time.Minute)
	return a.FetchCandles(ctx, symbol, timeframe, time.Time{}, end, limit)
}
