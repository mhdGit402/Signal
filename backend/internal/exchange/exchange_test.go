package exchange

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/signal-platform/backend/internal/domain"
)

type fakeRequest struct {
	start time.Time
	end   time.Time
	limit int
}

type fakeAdapter struct {
	mu      sync.Mutex
	candles []domain.Candle
	max     int
	future  *domain.Candle
	reqs    []fakeRequest
}

func (f *fakeAdapter) Code() string  { return "fake" }
func (f *fakeAdapter) Name() string  { return "Fake" }
func (f *fakeAdapter) MaxLimit() int { return f.max }

func (f *fakeAdapter) FetchCandles(ctx context.Context, symbol, timeframe string, start, end time.Time, limit int) ([]domain.Candle, error) {
	f.mu.Lock()
	f.reqs = append(f.reqs, fakeRequest{start: start, end: end, limit: limit})
	f.mu.Unlock()
	if limit <= 0 || limit > f.max {
		limit = f.max
	}
	var selected []domain.Candle
	for _, c := range f.candles {
		if !end.IsZero() && c.OpenTime.After(end) {
			continue
		}
		if !start.IsZero() && c.OpenTime.Before(start) {
			continue
		}
		selected = append(selected, c)
	}
	sort.Slice(selected, func(i, j int) bool { return selected[i].OpenTime.After(selected[j].OpenTime) })
	if len(selected) > limit {
		selected = selected[:limit]
	}
	sort.Slice(selected, func(i, j int) bool { return selected[i].OpenTime.Before(selected[j].OpenTime) })
	// Deliberately append a candle beyond `end` (simulating an adapter that
	// returns a little too much) so the range helper's own filter is exercised.
	if f.future != nil {
		selected = append(selected, *f.future)
	}
	return selected, nil
}

func (f *fakeAdapter) FetchTicker(ctx context.Context, symbol string) (domain.Ticker, error) {
	return domain.Ticker{}, fmt.Errorf("not implemented")
}

func makeCandles(n int) []domain.Candle {
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	out := make([]domain.Candle, n)
	for i := 0; i < n; i++ {
		open := base.Add(time.Duration(i) * time.Minute)
		out[i] = domain.Candle{
			Exchange: "fake", Symbol: "BTCUSDT", Timeframe: "1m",
			OpenTime: open, CloseTime: open.Add(time.Minute),
			Open: 100, High: 101, Low: 99, Close: 100, Volume: 1, Closed: true,
		}
	}
	return out
}

func TestFetchRangePaginatesBackwardsWithoutDuplicates(t *testing.T) {
	candles := makeCandles(2500)
	fake := &fakeAdapter{candles: candles, max: 1000}
	start := candles[0].OpenTime
	end := candles[len(candles)-1].OpenTime.Add(time.Minute)

	got, err := FetchRange(context.Background(), fake, "BTCUSDT", "1m", start, end, 5000)
	if err != nil {
		t.Fatalf("FetchRange: %v", err)
	}
	if len(got) != 2500 {
		t.Fatalf("candles=%d want 2500", len(got))
	}
	seen := map[int64]bool{}
	for i, c := range got {
		if i > 0 && !got[i-1].OpenTime.Before(c.OpenTime) {
			t.Fatalf("candles are not strictly ascending at %d", i)
		}
		key := c.OpenTime.UnixMilli()
		if seen[key] {
			t.Fatalf("duplicate candle at %d", i)
		}
		seen[key] = true
		if c.OpenTime.Before(start) || c.OpenTime.After(end) {
			t.Fatalf("candle %d outside requested range", i)
		}
	}
	if len(fake.reqs) < 3 {
		t.Fatalf("expected at least three upstream pages, got %d", len(fake.reqs))
	}
	for _, req := range fake.reqs {
		if req.end.After(end) {
			t.Fatalf("adapter was asked for candles after end: %v > %v", req.end, end)
		}
	}
}

func TestFetchRangeRejectsOversizedRange(t *testing.T) {
	candles := makeCandles(1200)
	fake := &fakeAdapter{candles: candles, max: 1000}
	start := candles[0].OpenTime
	end := candles[len(candles)-1].OpenTime.Add(time.Minute)
	_, err := FetchRange(context.Background(), fake, "BTCUSDT", "1m", start, end, 1000)
	if err == nil || !strings.Contains(err.Error(), "more than") {
		t.Fatalf("expected max-candle error, got %v", err)
	}
}

func TestFetchRangeFiltersFutureCandles(t *testing.T) {
	candles := makeCandles(50)
	future := candles[len(candles)-1]
	future.OpenTime = candles[len(candles)-1].OpenTime.Add(10 * time.Minute)
	future.CloseTime = future.OpenTime.Add(time.Minute)
	fake := &fakeAdapter{candles: candles, max: 1000, future: &future}
	end := candles[len(candles)-1].OpenTime
	got, err := FetchRange(context.Background(), fake, "BTCUSDT", "1m", candles[0].OpenTime, end, 1000)
	if err != nil {
		t.Fatalf("FetchRange: %v", err)
	}
	for _, c := range got {
		if c.OpenTime.After(end) {
			t.Fatalf("future candle %v leaked into the result", c.OpenTime)
		}
	}
}

func TestFetchClosedRangeDropsOpenCandle(t *testing.T) {
	candles := makeCandles(10)
	candles[len(candles)-1].Closed = false
	fake := &fakeAdapter{candles: candles, max: 1000}
	got, err := FetchClosedRange(context.Background(), fake, "BTCUSDT", "1m",
		candles[0].OpenTime, candles[len(candles)-1].OpenTime.Add(time.Minute), 1000)
	if err != nil {
		t.Fatalf("FetchClosedRange: %v", err)
	}
	if len(got) != 9 {
		t.Fatalf("closed candles=%d want 9", len(got))
	}
}

func TestFetchRecentHonoursMaxLimit(t *testing.T) {
	fake := &fakeAdapter{candles: makeCandles(50), max: 20}
	got, err := FetchRecent(context.Background(), fake, "BTCUSDT", "1m", 100)
	if err != nil {
		t.Fatalf("FetchRecent: %v", err)
	}
	if len(got) != 20 {
		t.Fatalf("candles=%d want 20", len(got))
	}
	if fake.reqs[0].limit != 20 {
		t.Fatalf("requested limit=%d want 20", fake.reqs[0].limit)
	}
}
