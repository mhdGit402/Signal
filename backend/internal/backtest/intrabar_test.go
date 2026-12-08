package backtest

import (
	"testing"

	"github.com/signal-platform/backend/internal/domain"
)

// TestIntrabarPathFollowsTheBarDirection pins the replay path: the bar's own
// direction decides which extreme is visited first, so the path never
// contradicts the candle's open and close.
func TestIntrabarPathFollowsTheBarDirection(t *testing.T) {
	bull := domain.Candle{Open: 100, High: 110, Low: 95, Close: 108}
	got := intrabarPath(bull)
	want := []float64{100, 110, 95, 108}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("bullish path=%v want %v", got, want)
		}
	}

	bear := domain.Candle{Open: 100, High: 110, Low: 95, Close: 97}
	got = intrabarPath(bear)
	want = []float64{100, 95, 110, 97}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("bearish path=%v want %v", got, want)
		}
	}

	if p := intrabarPath(domain.Candle{}); p != nil {
		t.Fatalf("a candle without prices has no path, got %v", p)
	}
}
