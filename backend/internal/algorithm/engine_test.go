package algorithm

import (
	"math"
	"testing"
	"time"

	"github.com/signal-platform/backend/internal/domain"
)

var testBase = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

func testCandle(index int, open, close float64) domain.Candle {
	high := math.Max(open, close) + 1
	low := math.Min(open, close) - 1
	openTime := testBase.Add(time.Duration(index) * time.Minute)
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
		Volume:    1,
		Closed:    true,
	}
}

func testInput(index int, candle domain.Candle, osc float64, color, ctColor string, ema, close float64) Input {
	return Input{
		Candle:     candle,
		Ready:      true,
		HARSIClose: osc,
		HARSIColor: color,
		CTColor:    ctColor,
		PriceEMA:   ema,
		EMAReady:   true,
	}
}

func testConfig(sensitivity string) domain.AlgoConfig {
	return domain.AlgoConfig{
		Sensitivity:   sensitivity,
		RSILength:     10,
		OpenSmoothing: 5,
		CTMALength:    30,
		CTMAType:      "SMA",
		UpperBand:     20,
		UpperExtreme:  30,
		LowerBand:     -20,
		LowerExtreme:  -30,
		Capital:       1000,
		Leverage:      1,
		FeeRate:       0,
	}
}

func TestShortSignalFullLifecycle(t *testing.T) {
	engine := New(testConfig(domain.SensitivityRegular), "binance", "BTCUSDT", "1m")
	engine.Seed(10, "red", 100)

	c0 := testCandle(0, 100, 100)
	engine.Process(testInput(0, c0, 25, "green", "red", 101, 100))
	if engine.State() != domain.StateExtremeDetected {
		t.Fatalf("state=%s want EXTREME_DETECTED", engine.State())
	}
	sig := engine.Current()
	if sig == nil || sig.Direction != domain.Short {
		t.Fatalf("expected SHORT setup, got %+v", sig)
	}

	// A green HARSI candle reverses the setup; the same candle also satisfies
	// the CT Volume + price EMA entry confirmation for a SHORT.
	c1 := testCandle(1, 100, 99)
	engine.Process(testInput(1, c1, 24, "red", "red", 101, 99))
	if engine.State() != domain.StateWaitingExitExtreme {
		t.Fatalf("state=%s want WAITING_EXIT_EXTREME", engine.State())
	}
	if sig.Status != domain.StatusActive {
		t.Fatalf("status=%s want ACTIVE", sig.Status)
	}
	if sig.EntryTime == nil || !sig.EntryTime.Equal(c1.OpenTime) {
		t.Fatalf("entry time=%v want confirmation candle open %v", sig.EntryTime, c1.OpenTime)
	}
	if sig.EntryPrice == nil || *sig.EntryPrice != 99 {
		t.Fatalf("entry price=%v want 99", sig.EntryPrice)
	}
	if sig.ReversalTime == nil || !sig.ReversalTime.Equal(c1.OpenTime) {
		t.Fatalf("reversal time=%v want %v", sig.ReversalTime, c1.OpenTime)
	}

	// The exit extreme is detected on this candle but the exit cannot complete
	// on the same candle even though it is already red.
	c2 := testCandle(2, 99, 98)
	engine.Process(testInput(2, c2, -31, "red", "red", 101, 98))
	if sig.ExitTime != nil {
		t.Fatal("exit must not complete on the same candle that first reaches the exit extreme")
	}
	if sig.ExitExtremeTime == nil || !sig.ExitExtremeTime.Equal(c2.OpenTime) {
		t.Fatalf("exit extreme time=%v want %v", sig.ExitExtremeTime, c2.OpenTime)
	}

	c3 := testCandle(3, 98, 97)
	engine.Process(testInput(3, c3, -32, "red", "red", 101, 97))
	if engine.State() != domain.StateIdle || engine.Current() != nil {
		t.Fatalf("trade should be complete, state=%s current=%v", engine.State(), engine.Current())
	}
	if sig.Status != domain.StatusCompleted {
		t.Fatalf("status=%s want COMPLETED", sig.Status)
	}
	if sig.ExitTime == nil || !sig.ExitTime.Equal(c3.OpenTime) || sig.ExitPrice == nil || *sig.ExitPrice != 97 {
		t.Fatalf("exit=%v @ %v want 97 @ %v", sig.ExitPrice, sig.ExitTime, c3.OpenTime)
	}
	wantQty := 1000.0 / 99.0
	if sig.Quantity == nil || math.Abs(*sig.Quantity-wantQty) > 1e-9 {
		t.Fatalf("quantity=%v want %v", sig.Quantity, wantQty)
	}
	if sig.RealizedPnL == nil || math.Abs(*sig.RealizedPnL-(99-97)*wantQty) > 1e-9 {
		t.Fatalf("realized pnl=%v want %v", sig.RealizedPnL, (99-97)*wantQty)
	}

	eventTypes := make([]string, 0, len(sig.Events))
	for _, ev := range sig.Events {
		eventTypes = append(eventTypes, ev.EventType)
	}
	wantEvents := []string{
		"EXTREME_DETECTED", "REVERSAL_DETECTED", "WAITING_ENTRY_CONFIRMATION",
		"ENTRY_CONFIRMED", "EXIT_MONITORING", "EXIT_EXTREME_DETECTED",
		"EXIT_REVERSAL_DETECTED", "COMPLETED",
	}
	if len(eventTypes) != len(wantEvents) {
		t.Fatalf("events=%v want %v", eventTypes, wantEvents)
	}
	for i := range wantEvents {
		if eventTypes[i] != wantEvents[i] {
			t.Fatalf("events=%v want %v", eventTypes, wantEvents)
		}
	}
}

func TestExitExtremeUsesOuterThresholdForRegular(t *testing.T) {
	engine := New(testConfig(domain.SensitivityRegular), "binance", "BTCUSDT", "1m")
	engine.Seed(10, "red", 100)

	engine.Process(testInput(0, testCandle(0, 100, 100), 25, "green", "red", 101, 100))
	engine.Process(testInput(1, testCandle(1, 100, 99), 24, "red", "red", 101, 99))
	sig := engine.Current()
	if sig == nil || sig.EntryTime == nil {
		t.Fatal("expected an active SHORT position")
	}

	// Entering the negative band (-25) is not an exit extreme for a regular
	// setup: exits always wait for the outer threshold (-30).
	engine.Process(testInput(2, testCandle(2, 99, 98), -25, "red", "red", 101, 98))
	if sig.ExitExtremeTime != nil {
		t.Fatalf("negative band entry must not be an exit extreme, got %v", sig.ExitExtremeTime)
	}

	engine.Process(testInput(3, testCandle(3, 98, 97), -31, "red", "red", 101, 97))
	if sig.ExitExtremeTime == nil {
		t.Fatal("outer extreme -31 should be an exit extreme")
	}
	if sig.ExitTime != nil {
		t.Fatal("exit must not complete on the same candle as the exit extreme")
	}
}

func TestOppositeExtremeInvalidatesBeforeConfirmation(t *testing.T) {
	engine := New(testConfig(domain.SensitivityRegular), "binance", "BTCUSDT", "1m")
	engine.Seed(10, "red", 100)

	engine.Process(testInput(0, testCandle(0, 100, 100), 25, "green", "red", 101, 100))
	if engine.Current() == nil || engine.Current().Direction != domain.Short {
		t.Fatal("expected SHORT setup")
	}
	shortSignal := engine.Current()

	engine.Process(testInput(1, testCandle(1, 100, 100), -25, "red", "red", 101, 100))
	if shortSignal.Status != domain.StatusInvalidated {
		t.Fatalf("short status=%s want INVALIDATED", shortSignal.Status)
	}
	if shortSignal.InvalidationReason != "OPPOSITE_EXTREME_BEFORE_CONFIRMATION" {
		t.Fatalf("invalidation reason=%q", shortSignal.InvalidationReason)
	}
	// The opposite extreme immediately qualifies as a new LONG setup.
	if engine.Current() == nil || engine.Current().Direction != domain.Long {
		t.Fatal("expected a new LONG setup on the opposite extreme candle")
	}
	if len(engine.Signals()) != 2 {
		t.Fatalf("signals=%d want 2", len(engine.Signals()))
	}
}

func TestEntryRequiresConfirmation(t *testing.T) {
	engine := New(testConfig(domain.SensitivityRegular), "binance", "BTCUSDT", "1m")
	engine.Seed(10, "red", 100)

	engine.Process(testInput(0, testCandle(0, 100, 100), 25, "green", "red", 101, 100))
	engine.Process(testInput(1, testCandle(1, 100, 99), 24, "red", "green", 101, 99))
	sig := engine.Current()
	if engine.State() != domain.StateWaitingEntryConfirmation {
		t.Fatalf("state=%s want WAITING_ENTRY_CONFIRMATION", engine.State())
	}
	if sig.EntryTime != nil {
		t.Fatal("entry must not be created without CT/EMA confirmation")
	}

	engine.Process(testInput(2, testCandle(2, 99, 98), 23, "red", "red", 101, 98))
	if engine.State() != domain.StateWaitingExitExtreme {
		t.Fatalf("state=%s want WAITING_EXIT_EXTREME", engine.State())
	}
	if sig.EntryTime == nil || !sig.EntryTime.Equal(testCandle(2, 0, 0).OpenTime) {
		t.Fatalf("entry time=%v", sig.EntryTime)
	}
}

func TestRegularSensitivityRequiresEnteringBand(t *testing.T) {
	engine := New(testConfig(domain.SensitivityRegular), "binance", "BTCUSDT", "1m")
	engine.Seed(19, "red", 100)
	engine.Process(testInput(0, testCandle(0, 100, 100), 31, "red", "red", 101, 100))
	if engine.Current() != nil {
		t.Fatal("a jump straight through the regular band must not create a setup")
	}

	engine = New(testConfig(domain.SensitivityRegular), "binance", "BTCUSDT", "1m")
	engine.Seed(15, "red", 100)
	engine.Process(testInput(0, testCandle(0, 100, 100), 20, "green", "red", 101, 100))
	if engine.Current() == nil || engine.Current().Direction != domain.Short {
		t.Fatal("entering the upper band at 20 should create a SHORT setup")
	}
}

func TestHighSensitivityRequiresCrossBeyondExtreme(t *testing.T) {
	engine := New(testConfig(domain.SensitivityHigh), "binance", "BTCUSDT", "1m")
	engine.Seed(15, "red", 100)
	engine.Process(testInput(0, testCandle(0, 100, 100), 30, "green", "red", 101, 100))
	if engine.Current() != nil {
		t.Fatal("touching 30 must not trigger high sensitivity")
	}
	engine.Process(testInput(1, testCandle(1, 100, 100), 30.1, "green", "red", 101, 100))
	if engine.Current() == nil || engine.Current().Direction != domain.Short {
		t.Fatal("crossing above 30 should create a SHORT setup")
	}
}

func TestHighSensitivityNegativeCross(t *testing.T) {
	engine := New(testConfig(domain.SensitivityHigh), "binance", "BTCUSDT", "1m")
	engine.Seed(-15, "green", 100)
	engine.Process(testInput(0, testCandle(0, 100, 100), -30, "green", "green", 99, 100))
	if engine.Current() != nil {
		t.Fatal("touching -30 must not trigger high sensitivity")
	}
	engine.Process(testInput(1, testCandle(1, 100, 100), -30.1, "green", "green", 99, 100))
	if engine.Current() == nil || engine.Current().Direction != domain.Long {
		t.Fatal("crossing below -30 should create a LONG setup")
	}
}

func TestNotReadyInputIsIgnored(t *testing.T) {
	engine := New(testConfig(domain.SensitivityRegular), "binance", "BTCUSDT", "1m")
	engine.Seed(10, "red", 100)
	in := testInput(0, testCandle(0, 100, 100), 25, "red", "red", 101, 100)
	in.Ready = false
	engine.Process(in)
	if engine.Current() != nil {
		t.Fatal("unready indicator input must be ignored")
	}
}

func TestConfigFingerprintTracksAlgorithmInputs(t *testing.T) {
	base := testConfig(domain.SensitivityRegular)
	a := ConfigFingerprint(base)
	base.RSILength++
	if a == ConfigFingerprint(base) {
		t.Fatal("fingerprint must change when RSI length changes")
	}
}

func TestPruneKeepsActiveSignal(t *testing.T) {
	engine := New(testConfig(domain.SensitivityRegular), "binance", "BTCUSDT", "1m")
	engine.Seed(10, "red", 100)
	engine.Process(testInput(0, testCandle(0, 100, 100), 25, "green", "red", 101, 100))
	if len(engine.Signals()) != 1 {
		t.Fatal("expected one signal")
	}
	engine.Prune(testBase.Add(24 * time.Hour))
	if len(engine.Signals()) != 1 {
		t.Fatal("active signal must not be pruned")
	}
}
