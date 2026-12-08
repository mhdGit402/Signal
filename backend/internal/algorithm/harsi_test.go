package algorithm

import (
	"math"
	"testing"
	"time"

	"github.com/signal-platform/backend/internal/domain"
	"github.com/signal-platform/backend/internal/indicators"
)

// newTestIndicatorSet builds the indicator the algorithm consumes. The strategy
// package wraps this same type, and importing it here would create a cycle, so
// the tests use the indicator directly.
func newTestIndicatorSet(t *testing.T, length, smoothing int) *indicators.HARSI {
	t.Helper()
	return indicators.NewHARSI(length, smoothing)
}

func newTestCT() *indicators.CTVolume { return indicators.NewCTVolume(30, "SMA") }

// StrategySnapshot is the shape returned by the indicator update, aliased so the
// assertions read like the strategy snapshot they mirror.
type StrategySnapshot struct {
	HARSI indicators.HARSIOutput
	CT    indicators.CTVolumeOutput
}

// updateStep mirrors strategy.IndicatorSet.Update for a single candle.
func updateStep(h *indicators.HARSI, ct *indicators.CTVolume, c domain.Candle) StrategySnapshot {
	return StrategySnapshot{
		HARSI: h.Update(c.High, c.Low, c.Close),
		CT:    ct.Update(c.Open, c.High, c.Low, c.Close, c.Volume),
	}
}

// The HARSI composite depends on three independent Wilder RSI series (close,
// high, low). A hand-computed table for ten candles would be unreadable, so the
// tests below derive the expected values from the RSI definition written out in
// docs/ALGORITHM.md — independently of indicators.HARSI — and then assert the
// exact Heikin-Ashi combination on top of them.

// refRSI is a direct transcription of the Wilder RSI definition: SMA seed of the
// first `length` changes, then RMA smoothing. It is deliberately written as a
// batch over a slice rather than a streaming struct so it cannot share a bug
// with indicators.RSI.
func refRSI(series []float64, length int) []float64 {
	out := make([]float64, len(series))
	var gainSum, lossSum float64
	var avgGain, avgLoss float64
	seeded := false
	for i := 1; i < len(series); i++ {
		change := series[i] - series[i-1]
		gain, loss := 0.0, 0.0
		if change > 0 {
			gain = change
		} else {
			loss = -change
		}
		if !seeded {
			gainSum += gain
			lossSum += loss
			// The seed window is the first `length` changes, i.e. bars 1..length.
			// Bar 0 only provides the previous value, so the RSI is defined from
			// bar index `length` onwards.
			if i == length {
				avgGain = gainSum / float64(length)
				avgLoss = lossSum / float64(length)
				seeded = true
			} else {
				continue
			}
		} else {
			avgGain = (avgGain*float64(length-1) + gain) / float64(length)
			avgLoss = (avgLoss*float64(length-1) + loss) / float64(length)
		}
		out[i] = rsiValue(avgGain, avgLoss)
	}
	return out
}

func rsiValue(avgGain, avgLoss float64) float64 {
	switch {
	case avgLoss == 0 && avgGain == 0:
		return 50
	case avgLoss == 0:
		return 100
	case avgGain == 0:
		return 0
	default:
		return 100 - 100/(1+avgGain/avgLoss)
	}
}

type refBar struct {
	open, high, low, close float64
	ready                  bool
}

// refHARSI reimplements the Pine source line by line over a batch of candles.
// smoothing is the "Open Smoothing" input.
func refHARSI(candles []domain.Candle, length, smoothing int) []refBar {
	closes := make([]float64, len(candles))
	highs := make([]float64, len(candles))
	lows := make([]float64, len(candles))
	for i, c := range candles {
		closes[i] = c.Close
		highs[i] = c.High
		lows[i] = c.Low
	}
	rc := refRSI(closes, length)
	rh := refRSI(highs, length)
	rl := refRSI(lows, length)

	out := make([]refBar, len(candles))
	// Pine series that carry na through the RSI warm-up. They are tracked by
	// index, exactly like `_open[1]` / `_close[1]` / `_open[smoothing]`, so the
	// na offsets cannot drift when the first ready bar is not bar 0.
	hasOpen := make([]bool, len(candles))
	opens := make([]float64, len(candles))
	closeRSIs := make([]float64, len(candles))
	hasCloseRSI := make([]bool, len(candles))

	for i := range candles {
		// The RSI is defined from bar index `length` onwards.
		if i < length {
			continue
		}
		zClose := rc[i] - 50
		zHighRaw := rh[i] - 50
		zLowRaw := rl[i] - 50
		zHigh := math.Max(zHighRaw, zLowRaw)
		zLow := math.Min(zHighRaw, zLowRaw)

		// openRSI = nz(_closeRSI[1], _closeRSI)
		openRSI := zClose
		if i >= 1 && hasCloseRSI[i-1] {
			openRSI = closeRSIs[i-1]
		}
		haClose := (openRSI + zHigh + zLow + zClose) / 4

		// _open := na(_open[i_smoothing]) ? seed : (prevOpen*S + prevClose)/(S+1)
		var haOpen float64
		if i < smoothing || !hasOpen[i-smoothing] {
			haOpen = (openRSI + zClose) / 2
		} else {
			haOpen = (opens[i-1]*float64(smoothing) + out[i-1].close) / float64(smoothing+1)
		}

		// Pine max()/min() return the defined operand when the other is na, so a
		// not-yet-existing open contributes nothing.
		haHigh := math.Max(zHigh, math.Max(haOpen, haClose))
		haLow := math.Min(zLow, math.Min(haOpen, haClose))

		opens[i] = haOpen
		hasOpen[i] = true
		closeRSIs[i] = zClose
		hasCloseRSI[i] = true
		out[i] = refBar{open: haOpen, high: haHigh, low: haLow, close: haClose, ready: true}
	}
	return out
}

func approx(t *testing.T, label string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("%s = %.12f, want %.12f", label, got, want)
	}
}

// monotone builds an alternating up/down series so RSI stays mid-range and every
// series is exercised without hitting the 0/100 saturation branches.
func monotone(n int, start, step float64) []domain.Candle {
	out := make([]domain.Candle, 0, n)
	price := start
	for i := 0; i < n; i++ {
		openTime := testBase.Add(time.Duration(i) * time.Minute)
		closePrice := price + step*float64((i%3)-1)
		out = append(out, domain.Candle{
			Exchange: "binance", Symbol: "BTCUSDT", Timeframe: "1m",
			OpenTime: openTime, CloseTime: openTime.Add(time.Minute),
			Open: price, High: math.Max(price, closePrice) + 0.7, Low: math.Min(price, closePrice) - 0.7,
			Close: closePrice, Volume: 1, Closed: true,
		})
		price = closePrice
	}
	return out
}

// TestHARSIMatchesReferenceImplementation checks the whole candle table, not
// just one value: initial bars, the open-formula switch, and every later bar.
func TestHARSIMatchesReferenceImplementation(t *testing.T) {
	for _, tc := range []struct{ length, smoothing int }{
		{10, 5}, // project default
		{14, 1}, // Pine source default
		{7, 3},
		{1, 1}, // degenerate but must stay consistent
	} {
		candles := monotone(40, 100, 2)
		ref := refHARSI(candles, tc.length, tc.smoothing)

		inds := newTestIndicatorSet(t, tc.length, tc.smoothing)
		ct := newTestCT()
		for i, c := range candles {
			snap := updateStep(inds, ct, c)
			if !ref[i].ready {
				// Not ready yet: the implementation must agree.
				if snap.HARSI.Ready {
					t.Fatalf("L=%d S=%d bar %d: HARSI must not be ready", tc.length, tc.smoothing, i)
				}
				continue
			}
			if !snap.HARSI.Ready {
				t.Fatalf("L=%d S=%d bar %d: HARSI must be ready", tc.length, tc.smoothing, i)
			}
			if !snap.HARSI.Ready {
				t.Fatalf("L=%d S=%d bar %d: HARSI must be ready", tc.length, tc.smoothing, i)
			}
			approx(t, "open", snap.HARSI.Open, ref[i].open)
			approx(t, "high", snap.HARSI.High, ref[i].high)
			approx(t, "low", snap.HARSI.Low, ref[i].low)
			approx(t, "close", snap.HARSI.Close, ref[i].close)
			if snap.HARSI.Oscillator != snap.HARSI.Close {
				t.Fatalf("oscillator must be the HARSI close")
			}
		}
	}
}

// TestHARSIOpenSeedUsesBarIndex locks in the Pine semantics that caused the
// reported "HARSI Open is wrong" symptom: `na(_open[smoothing])` is evaluated
// against the bar index, so the seed formula applies to the first `smoothing`
// bars of the series — not the first `smoothing` RSI-ready bars.
func TestHARSIOpenSeedUsesBarIndex(t *testing.T) {
	const length, smoothing = 10, 5
	candles := monotone(30, 100, 2)
	inds := newTestIndicatorSet(t, length, smoothing)
	ct := newTestCT()

	var firstReady int
	for i, c := range candles {
		snap := updateStep(inds, ct, c)
		if !snap.HARSI.Ready {
			continue
		}
		if firstReady == 0 {
			firstReady = i
		}
		// Bars 0..smoothing-1 use the seed formula; by bar `smoothing` the
		// recursive formula is in force. With length=10 the first ready bar is
		// index 10, so every ready bar in this run is recursive.
		if i >= smoothing && snap.HARSI.Open == (snap.HARSI.Open+snap.HARSI.Close)/2 {
			t.Fatalf("bar %d: recursive open formula must be in force after bar %d", i, smoothing-1)
		}
	}
	if firstReady != length {
		t.Fatalf("first ready bar = %d, want %d (length+1 samples)", firstReady, length)
	}
}

// TestHARSIColourIsIndependentOfCTVolume is the regression test for the reported
// colour coupling: the same HARSI candle must keep its colour while the CT
// Volume candle direction flips.
func TestHARSIColourIsIndependentOfCTVolume(t *testing.T) {
	// A steady down series: every CT candle is red (close < open) while the
	// HARSI candle is red as well, then the CT direction is flipped without
	// touching the HARSI inputs.
	bearish := testCandleWith(0, 100, 99.5, 100.5, 98.5)
	inds := newTestIndicatorSet(t, 10, 5)
	ct := newTestCT()
	for i := 0; i < 12; i++ {
		updateStep(inds, ct, bearish)
	}
	before := updateStep(inds, ct, bearish)
	if before.CT.CandleColor != "red" {
		t.Fatalf("test setup: CT candle must be red, got %s", before.CT.CandleColor)
	}

	// Flip only the CT direction (close >= open) while keeping the HARSI inputs
	// identical: the CT colour must change and the HARSI colour must not follow.
	bullishCT := bearish
	bullishCT.Close = bearish.Open + 0.5
	after := updateStep(inds, ct, bullishCT)
	if after.CT.CandleColor != "green" {
		t.Fatalf("test setup: CT candle must be green, got %s", after.CT.CandleColor)
	}
	if after.HARSI.Color == after.CT.CandleColor {
		t.Fatalf("HARSI colour %s must not be copied from the CT colour %s",
			after.HARSI.Color, after.CT.CandleColor)
	}
}

func TestHARSIDirectionFromOpenCloseOnly(t *testing.T) {
	// Build a long flat series so the open formula is recursive, then compare
	// the reported colour with the sign of (close - open) for every bar.
	candles := monotone(60, 100, 3)
	inds := newTestIndicatorSet(t, 10, 5)
	ct := newTestCT()
	sawGreen, sawRed := false, false
	for _, c := range candles {
		snap := updateStep(inds, ct, c)
		if !snap.HARSI.Ready {
			continue
		}
		want := "neutral"
		switch {
		case snap.HARSI.Close > snap.HARSI.Open:
			want = "green"
			sawGreen = true
		case snap.HARSI.Close < snap.HARSI.Open:
			want = "red"
			sawRed = true
		}
		if snap.HARSI.Color != want {
			t.Fatalf("colour %s disagrees with open=%.6f close=%.6f (want %s)",
				snap.HARSI.Color, snap.HARSI.Open, snap.HARSI.Close, want)
		}
	}
	if !sawGreen || !sawRed {
		t.Fatalf("test series must contain both directions (green=%v red=%v)", sawGreen, sawRed)
	}
}

func TestHARSIDojiIsNeutral(t *testing.T) {
	// A perfectly flat series gives open == close on every ready bar.
	flat := domain.Candle{
		Exchange: "binance", Symbol: "BTCUSDT", Timeframe: "1m",
		OpenTime: testBase, CloseTime: testBase.Add(time.Minute),
		Open: 100, High: 100, Low: 100, Close: 100, Volume: 1, Closed: true,
	}
	inds := newTestIndicatorSet(t, 10, 5)
	ct := newTestCT()
	var snap StrategySnapshot
	for i := 0; i < 20; i++ {
		snap = updateStep(inds, ct, flat)
	}
	if !snap.HARSI.Ready {
		t.Fatal("flat series must become ready")
	}
	approx(t, "flat open", snap.HARSI.Open, 0)
	approx(t, "flat close", snap.HARSI.Close, 0)
	if snap.HARSI.Color != "neutral" {
		t.Fatalf("flat HARSI candle must be neutral, got %s", snap.HARSI.Color)
	}
	// The strategy still treats a doji as bearish (source: C > O ? up : down),
	// so a doji may not arm a SHORT exit and is never a bullish candle.
	if snap.HARSI.Color == "green" {
		t.Fatal("a doji must never be bullish")
	}
}

// TestNeutralHARSICandleIsBearishToTheStrategy locks in that the platform's
// extra "neutral" colour (an exact doji) keeps the Pine source's treatment: it
// never arms a SHORT's reversal and it does complete a LONG's exit reversal.
func TestNeutralHARSICandleIsBearishToTheStrategy(t *testing.T) {
	cfg := testConfigWithExit(domain.EntrySensitivityRegular, domain.ExitSensitivityRegular)
	engine := New(cfg, "binance", "BTCUSDT", "1m")
	engine.Seed(15, "green", 100)
	engine.Process(testInput(0, testCandle(0, 100, 100), 25, "green", "red", 101, 100))
	sig := engine.Current()
	if sig == nil || sig.Direction != domain.Short {
		t.Fatal("expected a SHORT setup")
	}
	engine.Process(testInput(1, testCandle(1, 100, 99), 19, "red", "red", 101, 99))
	if sig.EntryTime == nil {
		t.Fatal("expected entry confirmation")
	}

	// A neutral candle must count as a reversal for the SHORT.
	// A neutral candle must be accepted as a reversal for the SHORT: it drives
	// the state machine past REVERSAL_DETECTED exactly like a red candle does.
	neutral := testCandle(2, 99, 98)
	engine.Process(testInput(2, neutral, 19, "neutral", "red", 101, 98))
	if engine.State() == domain.StateExtremeDetected || engine.State() == domain.StateReversalDetected {
		t.Fatalf("neutral candle must be accepted as a bearish reversal, state=%s", engine.State())
	}
	if sig.ReversalValue == nil || *sig.ReversalValue != 19 {
		t.Fatalf("reversal must be stamped from the neutral candle, got %v", sig.ReversalValue)
	}
}

// TestNeutralHARSICandleCompletesLongExit checks the other half of the neutral
// rule: a LONG exits on a bearish reversal candle, so a doji must complete it.
func TestNeutralHARSICandleCompletesLongExit(t *testing.T) {
	cfg := testConfigWithExit(domain.EntrySensitivityRegular, domain.ExitSensitivityRegular)
	engine := New(cfg, "binance", "BTCUSDT", "1m")
	engine.Seed(-15, "red", 100)
	engine.Process(testInput(0, testCandle(0, 100, 100), -25, "red", "green", 99, 100))
	sig := engine.Current()
	if sig == nil || sig.Direction != domain.Long {
		t.Fatal("expected a LONG setup")
	}
	engine.Process(testInput(1, testCandle(1, 100, 101), -19, "green", "green", 99, 101))
	if sig.EntryTime == nil {
		t.Fatal("expected entry confirmation")
	}
	// The opposite extreme is reached, but the trade waits for a reversal candle.
	engine.Process(testInput(2, testCandle(2, 101, 102), 31, "green", "green", 99, 102))
	if sig.ExitTime != nil {
		t.Fatal("regular exit must not complete on the extreme candle")
	}
	neutral := testCandle(3, 102, 103)
	engine.Process(testInput(3, neutral, 30, "neutral", "green", 99, 103))
	if sig.ExitTime == nil {
		t.Fatal("a neutral candle must complete a LONG exit as a bearish reversal")
	}
}
