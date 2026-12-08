package strategy

import (
	"testing"
	"time"

	"github.com/signal-platform/backend/internal/domain"
)

func previewConfig() domain.AlgoConfig {
	return domain.AlgoConfig{
		RSILength:     10,
		OpenSmoothing: 5,
		CTMALength:    30,
		CTMAType:      "SMA",
	}
}

func previewCandle(index int, open, close float64) domain.Candle {
	openTime := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(index) * time.Minute)
	high := open
	low := open
	if close > high {
		high = close
	}
	if close < low {
		low = close
	}
	return domain.Candle{
		Exchange:  "binance",
		Symbol:    "BTCUSDT",
		Timeframe: "1m",
		OpenTime:  openTime,
		CloseTime: openTime.Add(time.Minute),
		Open:      open,
		High:      high,
		Low:       low,
		Close:     close,
		Volume:    10 + float64(index%7),
		Closed:    true,
	}
}

// TestPreviewDoesNotMutateConfirmedState is the core guarantee behind the
// real-time extreme-exit rule: previewing the forming candle must not advance
// the confirmed indicator state that entries and regular exits rely on.
func TestPreviewDoesNotMutateConfirmedState(t *testing.T) {
	cfg := previewConfig()
	withPreview := NewIndicatorSet(cfg)
	control := NewIndicatorSet(cfg)

	for i := 0; i < 60; i++ {
		candle := previewCandle(i, 100+float64(i%5), 100+float64(i%7))
		if got, want := withPreview.Update(candle), control.Update(candle); got != want {
			t.Fatalf("warm-up snapshot diverged at %d: %+v != %+v", i, got, want)
		}
	}

	// Preview a forming candle that would change the indicator values if it
	// mutated state (a large move in both directions).
	forming := previewCandle(60, 100, 250)
	preview := withPreview.Preview(forming)
	if !preview.HARSI.Ready {
		t.Fatal("preview should be ready after warm-up")
	}

	// The next confirmed candle must produce exactly the same result as an
	// indicator set that never previewed anything.
	next := previewCandle(61, 250, 180)
	got := withPreview.Update(next)
	want := control.Update(next)
	if got != want {
		t.Fatalf("preview mutated confirmed state: got %+v want %+v", got, want)
	}
}

func TestPreviewReflectsFormingCandleWithoutAdvancing(t *testing.T) {
	cfg := previewConfig()
	set := NewIndicatorSet(cfg)
	for i := 0; i < 60; i++ {
		set.Update(previewCandle(i, 100, 101))
	}

	low := set.Preview(previewCandle(60, 100, 40))
	high := set.Preview(previewCandle(60, 100, 400))

	// Two previews from the same confirmed state must be independent: the
	// second call must not build on the first.
	if high.HARSI.Close == low.HARSI.Close {
		t.Fatalf("preview ignored the supplied forming candle: low=%v high=%v", low.HARSI.Close, high.HARSI.Close)
	}
	if high.HARSI.Close <= low.HARSI.Close {
		t.Fatalf("higher preview close should raise the oscillator: low=%v high=%v", low.HARSI.Close, high.HARSI.Close)
	}
}
