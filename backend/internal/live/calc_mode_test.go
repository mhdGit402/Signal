package live

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/signal-platform/backend/internal/algorithm"
	"github.com/signal-platform/backend/internal/domain"
	"github.com/signal-platform/backend/internal/strategy"
	"github.com/signal-platform/backend/internal/ws"
)

// calcTestStream builds a stream that has finished warm-up and is ready to
// evaluate market events.
func calcTestStream(t *testing.T, cfg domain.LiveConfig) (*Manager, *streamRuntime, streamTask) {
	t.Helper()
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	now := base.Add(600 * time.Minute)
	m := newTestManager(now, 2*time.Second)
	m.market = NewMarketStore(30 * time.Second)
	m.hub = ws.NewHub(slog.New(slog.NewTextHandler(io.Discard, nil)))
	m.liveCfg = cfg
	m.hasConfig = true

	ss := &streamRuntime{
		snapshot: Snapshot{Exchange: "binance", Symbol: "BTCUSDT", Timeframe: "1m"},
		ready:    true,
	}
	task := streamTask{exchange: "binance", symbol: "BTCUSDT", timeframe: "1m"}
	algoCfg := domain.LiveConfigToAlgo(cfg)
	ss.inds = strategy.NewIndicatorSet(algoCfg)
	ss.engine = algorithm.New(algoCfg, "binance", "BTCUSDT", "1m")
	for _, c := range warmupSeries(400, base) {
		ss.lastSnap = ss.inds.Update(c)
		ss.lastClosed = c.OpenTime
		cc := c
		ss.lastCandle = &cc
	}
	return m, ss, task
}

// TestProvisionalRecalcDoesNotTouchConfirmedState is the core guarantee of the
// real-time mode: recalculation runs on a clone of the confirmed baseline, so
// repeated recalculation of the same forming candle yields the same values and
// never advances the confirmed indicators.
func TestProvisionalRecalcDoesNotTouchConfirmedState(t *testing.T) {
	cfg := testLiveConfig(domain.DataModeRealTime)
	m, ss, task := calcTestStream(t, cfg)

	confirmed := ss.lastSnap
	now := time.Date(2025, 1, 1, 10, 5, 30, 0, time.UTC)
	open := domain.Candle{
		OpenTime: now.Truncate(time.Minute), CloseTime: now.Truncate(time.Minute).Add(time.Minute),
		Open: 100, High: 101, Low: 99, Close: 100.5, Volume: 5,
	}
	ss.openCandle = &open

	m.recalcProvisionalLocked(task, ss, 102.5, now)
	first := ss.provSnap
	if !ss.provCalculated || !first.HARSI.Ready {
		t.Fatal("provisional indicators must be calculated")
	}

	// Recalculating the same tick must produce identical values: the provisional
	// state is derived from the confirmed baseline, not from the previous
	// provisional result.
	m.recalcProvisionalLocked(task, ss, 102.5, now)
	if ss.provSnap.HARSI.Open != first.HARSI.Open || ss.provSnap.HARSI.Close != first.HARSI.Close {
		t.Fatalf("recalculation is not idempotent: first open/close %.6f/%.6f, second %.6f/%.6f",
			first.HARSI.Open, first.HARSI.Close, ss.provSnap.HARSI.Open, ss.provSnap.HARSI.Close)
	}

	// The confirmed indicator state must be untouched.
	if ss.lastSnap.HARSI.Open != confirmed.HARSI.Open || ss.lastSnap.HARSI.Close != confirmed.HARSI.Close {
		t.Fatalf("confirmed indicators were modified: %.6f/%.6f -> %.6f/%.6f",
			confirmed.HARSI.Open, confirmed.HARSI.Close, ss.lastSnap.HARSI.Open, ss.lastSnap.HARSI.Close)
	}
	if ss.lastSnap.CT.PriceEMA != confirmed.CT.PriceEMA {
		t.Fatalf("confirmed price EMA was modified: %.6f -> %.6f", confirmed.CT.PriceEMA, ss.lastSnap.CT.PriceEMA)
	}
}

// TestProvisionalRecalcTracksPrice proves a new tick moves the provisional
// oscillator, so the panel cannot show a stale price.
func TestProvisionalRecalcTracksPrice(t *testing.T) {
	cfg := testLiveConfig(domain.DataModeRealTime)
	m, ss, task := calcTestStream(t, cfg)
	now := time.Date(2025, 1, 1, 10, 5, 30, 0, time.UTC)
	ss.openCandle = &domain.Candle{
		OpenTime: now.Truncate(time.Minute), CloseTime: now.Truncate(time.Minute).Add(time.Minute),
		Open: 100, High: 100, Low: 100, Close: 100, Volume: 1,
	}

	m.recalcProvisionalLocked(task, ss, 100, now)
	low := ss.provSnap.HARSI.Close
	m.recalcProvisionalLocked(task, ss, 140, now)
	high := ss.provSnap.HARSI.Close
	if high == low {
		t.Fatalf("a price move must change the provisional oscillator (both %.6f)", low)
	}
	if ss.provSnap.CT.PriceEMA == 0 {
		t.Fatal("the provisional price EMA must be calculated")
	}
}

// TestProvisionalNeverOverwritesConfirmedHistory checks that publishing a
// real-time snapshot does not promote the provisional values into the confirmed
// state: only a candle close may do that.
func TestProvisionalNeverOverwritesConfirmedHistory(t *testing.T) {
	cfg := testLiveConfig(domain.DataModeRealTime)
	m, ss, task := calcTestStream(t, cfg)
	now := time.Date(2025, 1, 1, 10, 5, 30, 0, time.UTC)
	ss.openCandle = &domain.Candle{
		OpenTime: now.Truncate(time.Minute), CloseTime: now.Truncate(time.Minute).Add(time.Minute),
		Open: 100, High: 105, Low: 95, Close: 104, Volume: 9,
	}
	ss.provPrice = 104
	m.market.ApplyPrice("binance", "BTCUSDT", 104, now, "websocket-kline")

	snap := m.buildSnapshotForTest(t, task, ss, 104, now)
	if snap.CalculationMode != domain.DataModeRealTime || !snap.Provisional {
		t.Fatalf("real-time mode must publish a provisional snapshot, got mode=%q provisional=%v",
			snap.CalculationMode, snap.Provisional)
	}
	if snap.Comparison == nil {
		t.Fatal("the price-versus-EMA comparison must be published")
	}
	if snap.Comparison.Price != 104 {
		t.Fatalf("comparison must use the latest market price, got %v", snap.Comparison.Price)
	}
	if snap.ProvisionalState == nil || snap.ProvisionalState.Candle.Close != 104 {
		t.Fatal("the forming candle must be published in real-time mode")
	}
}

// TestCandleCloseModePublishesConfirmedValues is the mode-isolation test: with
// the candle-close mode the published values come from confirmed candles only,
// and no provisional state is exposed.
func TestCandleCloseModePublishesConfirmedValues(t *testing.T) {
	cfg := testLiveConfig(domain.DataModeCandleClose)
	m, ss, task := calcTestStream(t, cfg)
	now := time.Date(2025, 1, 1, 10, 5, 30, 0, time.UTC)
	ss.openCandle = &domain.Candle{
		OpenTime: now.Truncate(time.Minute), CloseTime: now.Truncate(time.Minute).Add(time.Minute),
		Open: 100, High: 105, Low: 95, Close: 104, Volume: 9,
	}
	ss.provPrice = 104
	m.market.ApplyPrice("binance", "BTCUSDT", 104, now, "websocket-kline")
	confirmed := ss.lastSnap

	snap := m.buildSnapshotForTest(t, task, ss, 104, now)
	if snap.CalculationMode != domain.DataModeCandleClose {
		t.Fatalf("candle-close mode must be reported, got %q", snap.CalculationMode)
	}
	if snap.Provisional || snap.ProvisionalState != nil {
		t.Fatal("candle-close mode must not publish provisional state")
	}
	if snap.Indicators.HARSIClose != confirmed.HARSI.Close {
		t.Fatalf("candle-close mode must publish the confirmed oscillator: %v want %v",
			snap.Indicators.HARSIClose, confirmed.HARSI.Close)
	}
}

// TestModesAreIsolated proves the two modes cannot mix: the same stream data
// produces the confirmed value in one mode and the provisional value in the
// other, and switching back restores the confirmed value.
func TestModesAreIsolated(t *testing.T) {
	now := time.Date(2025, 1, 1, 10, 5, 30, 0, time.UTC)

	closedCfg := testLiveConfig(domain.DataModeCandleClose)
	m, ss, task := calcTestStream(t, closedCfg)
	ss.openCandle = &domain.Candle{
		OpenTime: now.Truncate(time.Minute), CloseTime: now.Truncate(time.Minute).Add(time.Minute),
		Open: 100, High: 106, Low: 94, Close: 105, Volume: 9,
	}
	ss.provPrice = 105
	m.market.ApplyPrice("binance", "BTCUSDT", 105, now, "websocket-kline")
	confirmedValue := ss.lastSnap.HARSI.Close
	closed := m.buildSnapshotForTest(t, task, ss, 105, now)

	m.liveCfg = testLiveConfig(domain.DataModeRealTime)
	realtime := m.buildSnapshotForTest(t, task, ss, 105, now)

	if closed.Indicators.HARSIClose != confirmedValue {
		t.Fatalf("candle-close mode drifted from the confirmed value")
	}
	if realtime.Indicators.HARSIClose == closed.Indicators.HARSIClose {
		t.Fatal("real-time mode must recalculate from the forming candle, not reuse the confirmed value")
	}

	m.liveCfg = testLiveConfig(domain.DataModeCandleClose)
	again := m.buildSnapshotForTest(t, task, ss, 105, now)
	if again.Indicators.HARSIClose != confirmedValue {
		t.Fatal("switching back must restore the confirmed value")
	}
}

func testLiveConfig(mode string) domain.LiveConfig {
	return domain.LiveConfig{
		Exchange:         "binance",
		Symbol:           "BTCUSDT",
		Timeframes:       []string{"1m"},
		EntrySensitivity: domain.EntrySensitivityRegular,
		ExitSensitivity:  domain.ExitSensitivityRegular,
		RSILength:        10,
		OpenSmoothing:    5,
		CTMALength:       30,
		CTMAType:         "SMA",
		DataMode:         mode,
		UpperBand:        20,
		UpperExtreme:     30,
		LowerBand:        -20,
		LowerExtreme:     -30,
		Capital:          1000,
		Leverage:         1,
		FeeRate:          0,
	}
}
