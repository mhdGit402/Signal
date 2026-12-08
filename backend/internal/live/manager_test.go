package live

import (
	"context"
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

	// A candle older than two timeframes means the stream stalled. Rather than
	// switching intrabar evaluation off (which silently disabled the extreme
	// exit rule), the candle is repaired against the clock: it is moved to the
	// current bucket and seeded from the last known price.
	stale := domain.Candle{OpenTime: now.Add(-3 * time.Minute), Close: 100}
	ss = &streamRuntime{openCandle: &stale}
	got := currentOpenCandle(ss, "1m", now)
	if got == nil {
		t.Fatal("a stalled stream must still yield a repaired forming candle")
	}
	if !got.OpenTime.Equal(now.Truncate(time.Minute)) {
		t.Fatalf("repaired candle open time=%v want the current bucket %v", got.OpenTime, now.Truncate(time.Minute))
	}
	if got.Close != 100 || got.High != 100 || got.Low != 100 {
		t.Fatalf("repaired candle must be seeded from the last known price, got %+v", got)
	}

	// With no price information at all there is nothing to evaluate.
	ss = &streamRuntime{openCandle: &domain.Candle{OpenTime: now.Add(-3 * time.Minute)}}
	if got := currentOpenCandle(ss, "1m", now); got != nil {
		t.Fatalf("a stale candle without a price must be rejected, got %+v", got)
	}

	// Unknown timeframes cannot be reasoned about and are rejected.
	ss = &streamRuntime{openCandle: &open}
	if got := currentOpenCandle(ss, "7m", now); got != nil {
		t.Fatalf("unsupported timeframe must be rejected, got %+v", got)
	}
}

// buildSnapshotForTest drives the real snapshot path for a stream without a
// running manager, so the tests assert on what the UI would receive.
func (m *Manager) buildSnapshotForTest(t *testing.T, task streamTask, ss *streamRuntime, price float64, now time.Time) Snapshot {
	t.Helper()
	m.mu.RLock()
	ss.mu.Lock()
	defer ss.mu.Unlock()
	defer m.mu.RUnlock()
	m.evaluateLocked(context.Background(), task, ss, true)
	return ss.snapshot
}
