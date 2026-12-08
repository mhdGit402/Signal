package live

import (
	"testing"
	"time"

	"github.com/signal-platform/backend/internal/domain"
)

func TestCurrentOpenCandleGuardsStaleAndMissingCandles(t *testing.T) {
	now := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)

	if got := currentOpenCandle(&streamRuntime{}, "1m", now); got != nil {
		t.Fatalf("nil open candle must yield nil, got %+v", got)
	}

	open := domain.Candle{OpenTime: now.Add(-30 * time.Second)}
	ss := &streamRuntime{openCandle: &open}
	if got := currentOpenCandle(ss, "1m", now); got == nil {
		t.Fatal("fresh open candle should be usable for intrabar evaluation")
	}

	// A candle older than two timeframes means the stream stalled; real-time
	// evaluation must not act on it.
	stale := domain.Candle{OpenTime: now.Add(-3 * time.Minute)}
	ss = &streamRuntime{openCandle: &stale}
	if got := currentOpenCandle(ss, "1m", now); got != nil {
		t.Fatalf("stale open candle must be rejected, got %+v", got)
	}

	// Unknown timeframes cannot be reasoned about and are rejected.
	ss = &streamRuntime{openCandle: &open}
	if got := currentOpenCandle(ss, "7m", now); got != nil {
		t.Fatalf("unsupported timeframe must be rejected, got %+v", got)
	}
}
