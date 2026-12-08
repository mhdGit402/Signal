package indicators

import (
	"math"
	"testing"
)

func almostEqual(a, b float64) bool {
	return math.Abs(a-b) <= 1e-9
}

func TestRSIKnownValues(t *testing.T) {
	rsi := NewRSI(3)
	inputs := []float64{1, 2, 3, 4}
	var value float64
	var ready bool
	for _, v := range inputs {
		value, ready = rsi.Update(v)
	}
	if !ready {
		t.Fatal("expected RSI to be ready after length+1 samples")
	}
	if !almostEqual(value, 100) {
		t.Fatalf("monotonic RSI = %v, want 100", value)
	}

	flat := NewRSI(3)
	for _, v := range []float64{5, 5, 5, 5} {
		value, ready = flat.Update(v)
	}
	if !ready || !almostEqual(value, 50) {
		t.Fatalf("flat RSI = %v ready=%v, want 50", value, ready)
	}

	alternating := NewRSI(2)
	want := []float64{0, 0, 50, 75, 37.5, 68.75}
	for i, v := range []float64{1, 2, 1, 2, 1, 2} {
		value, ready = alternating.Update(v)
		if i < 2 {
			if ready {
				t.Fatalf("RSI became ready early at sample %d", i)
			}
			continue
		}
		if !ready {
			t.Fatalf("RSI not ready at sample %d", i)
		}
		if !almostEqual(value, want[i]) {
			t.Fatalf("alternating RSI[%d] = %v, want %v", i, value, want[i])
		}
	}
}

func TestEMAAndSMA(t *testing.T) {
	ema := NewEMA(3)
	var value float64
	var ready bool
	for _, v := range []float64{1, 2, 3} {
		value, ready = ema.Update(v)
	}
	if !ready || !almostEqual(value, 2) {
		t.Fatalf("EMA seed = %v ready=%v, want 2", value, ready)
	}
	if value, _ = ema.Update(4); !almostEqual(value, 3) {
		t.Fatalf("EMA after 4 = %v, want 3", value)
	}
	if value, _ = ema.Update(5); !almostEqual(value, 4) {
		t.Fatalf("EMA after 5 = %v, want 4", value)
	}

	sma := NewSMA(3)
	for _, v := range []float64{1, 2} {
		if _, ready = sma.Update(v); ready {
			t.Fatal("SMA became ready early")
		}
	}
	if value, ready = sma.Update(3); !ready || !almostEqual(value, 2) {
		t.Fatalf("SMA seed = %v ready=%v, want 2", value, ready)
	}
	if value, _ = sma.Update(6); !almostEqual(value, 11.0/3.0) {
		t.Fatalf("SMA window = %v, want %v", value, 11.0/3.0)
	}
}

// refRSI is a batch reference implementation of Pine's ta.rsi used to verify
// the streaming port. Values before the warm-up are NaN.
func refRSI(values []float64, length int) []float64 {
	out := make([]float64, len(values))
	for i := range out {
		out[i] = math.NaN()
	}
	if len(values) <= length {
		return out
	}
	gains := make([]float64, len(values))
	losses := make([]float64, len(values))
	for i := 1; i < len(values); i++ {
		change := values[i] - values[i-1]
		if change > 0 {
			gains[i] = change
		} else if change < 0 {
			losses[i] = -change
		}
	}
	var gainSum, lossSum float64
	for i := 1; i <= length; i++ {
		gainSum += gains[i]
		lossSum += losses[i]
	}
	avgGain := gainSum / float64(length)
	avgLoss := lossSum / float64(length)
	rsiValue := func() float64 {
		if avgLoss == 0 {
			if avgGain == 0 {
				return 50
			}
			return 100
		}
		if avgGain == 0 {
			return 0
		}
		return 100 - 100/(1+avgGain/avgLoss)
	}
	out[length] = rsiValue()
	for i := length + 1; i < len(values); i++ {
		avgGain = (avgGain*float64(length-1) + gains[i]) / float64(length)
		avgLoss = (avgLoss*float64(length-1) + losses[i]) / float64(length)
		out[i] = rsiValue()
	}
	return out
}

func refHARSI(high, low, close []float64, length, smoothing int) []HARSIOutput {
	rc := refRSI(close, length)
	rh := refRSI(high, length)
	rl := refRSI(low, length)
	out := make([]HARSIOutput, len(close))
	var prevZ float64
	var hasPrev bool
	var prevOpen, prevClose float64
	hasOpen := make([]bool, len(close))
	opens := make([]float64, len(close))
	closes := make([]float64, len(close))
	for i := range close {
		if math.IsNaN(rc[i]) || math.IsNaN(rh[i]) || math.IsNaN(rl[i]) {
			out[i] = HARSIOutput{Ready: false, Color: ColorRed}
			continue
		}
		zc := rc[i] - 50
		zh := math.Max(rh[i]-50, rl[i]-50)
		zl := math.Min(rh[i]-50, rl[i]-50)
		openRSI := zc
		if hasPrev {
			openRSI = prevZ
		}
		haClose := (openRSI + zh + zl + zc) / 4
		var haOpen float64
		// Pine evaluates `na(_open[i_smoothing])` against the bar index, so the
		// seed formula applies for the first `smoothing` bars of the series.
		if i < smoothing || !hasOpen[i-smoothing] {
			haOpen = (openRSI + zc) / 2
		} else {
			haOpen = (prevOpen*float64(smoothing) + prevClose) / float64(smoothing+1)
		}
		haHigh := math.Max(zh, math.Max(haOpen, haClose))
		haLow := math.Min(zl, math.Min(haOpen, haClose))
		color := CandleDirection(haOpen, haClose)
		out[i] = HARSIOutput{
			Ready: true, Open: haOpen, High: haHigh, Low: haLow, Close: haClose,
			RSI: zc, RawRSI: rc[i], Color: color, Oscillator: haClose,
		}
		prevZ = zc
		hasPrev = true
		prevOpen = haOpen
		prevClose = haClose
		hasOpen[i] = true
		opens[i] = haOpen
		closes[i] = haClose
	}
	return out
}

func TestHARSIMatchesBatchReference(t *testing.T) {
	n := 400
	high := make([]float64, n)
	low := make([]float64, n)
	close := make([]float64, n)
	for i := 0; i < n; i++ {
		base := 100 + 10*math.Sin(float64(i)/7) + 3*math.Cos(float64(i)/3)
		close[i] = base
		high[i] = base + 2 + math.Abs(math.Sin(float64(i)/5))
		low[i] = base - 2 - math.Abs(math.Cos(float64(i)/6))
	}
	cases := []struct{ length, smoothing int }{{5, 1}, {10, 3}, {14, 5}, {3, 5}}
	for _, tc := range cases {
		want := refHARSI(high, low, close, tc.length, tc.smoothing)
		got := NewHARSI(tc.length, tc.smoothing)
		for i := 0; i < n; i++ {
			output := got.Update(high[i], low[i], close[i])
			if output.Ready != want[i].Ready {
				t.Fatalf("length=%d smooth=%d bar=%d readiness=%v want %v", tc.length, tc.smoothing, i, output.Ready, want[i].Ready)
			}
			if !output.Ready {
				continue
			}
			values := []struct {
				name      string
				got, want float64
			}{
				{"open", output.Open, want[i].Open},
				{"high", output.High, want[i].High},
				{"low", output.Low, want[i].Low},
				{"close", output.Close, want[i].Close},
				{"rsi", output.RSI, want[i].RSI},
			}
			for _, v := range values {
				if math.Abs(v.got-v.want) > 1e-9 {
					t.Fatalf("length=%d smooth=%d bar=%d %s=%v want %v", tc.length, tc.smoothing, i, v.name, v.got, v.want)
				}
			}
			if output.Color != want[i].Color {
				t.Fatalf("length=%d smooth=%d bar=%d color=%s want %s", tc.length, tc.smoothing, i, output.Color, want[i].Color)
			}
		}
	}
}

func TestHARSIMonotonicSeriesConvergesToZeroMedian(t *testing.T) {
	harsi := NewHARSI(5, 3)
	var out HARSIOutput
	for i := 1; i <= 120; i++ {
		out = harsi.Update(float64(i)+1, float64(i)-1, float64(i))
	}
	if !out.Ready {
		t.Fatal("HARSI should be ready")
	}
	if !almostEqual(out.Close, 50) || !almostEqual(out.Open, 50) || !almostEqual(out.RSI, 50) {
		t.Fatalf("increasing series should settle at zero-median 50, got open=%v close=%v rsi=%v", out.Open, out.Close, out.RSI)
	}
	if out.Color != ColorNeutral {
		t.Fatalf("doji close==open should be neutral, got %s", out.Color)
	}
}

func TestHARSIColorMatchesBody(t *testing.T) {
	harsi := NewHARSI(6, 2)
	for i := 0; i < 300; i++ {
		base := 250 + 60*math.Sin(float64(i)/9) + 20*math.Cos(float64(i)/2.5)
		out := harsi.Update(base+4, base-4, base)
		if !out.Ready {
			continue
		}
		switch out.Color {
		case ColorGreen:
			if !(out.Close > out.Open) {
				t.Fatalf("green bar with close %v <= open %v", out.Close, out.Open)
			}
		case ColorRed:
			if out.Close > out.Open {
				t.Fatalf("red bar with close %v > open %v", out.Close, out.Open)
			}
		case ColorNeutral:
			if out.Close != out.Open {
				t.Fatalf("neutral bar with close %v != open %v", out.Close, out.Open)
			}
		default:
			t.Fatalf("unexpected color %q", out.Color)
		}
	}
}

func TestCTVolumeCandleColorAndMA(t *testing.T) {
	ct := NewCTVolume(3, "SMA")
	checks := []struct {
		open, close, volume float64
		wantColor           string
	}{
		{10, 11, 1, ColorGreen},
		{11, 10, 2, ColorRed},
		{10, 10, 3, ColorGreen}, // doji is up/green in the source
	}
	for i, c := range checks {
		out := ct.Update(c.open, c.open+1, c.open-1, c.close, c.volume)
		if out.CandleColor != c.wantColor {
			t.Fatalf("candle %d color=%s want %s", i, out.CandleColor, c.wantColor)
		}
		if i == 2 {
			if !out.Ready {
				t.Fatal("volume SMA should be ready after three volumes")
			}
			if !almostEqual(out.VolumeMA, 2) {
				t.Fatalf("volume SMA=%v want 2", out.VolumeMA)
			}
			if !out.VolumeAboveMA {
				t.Fatal("volume equal to MA should count as above (>=)")
			}
		}
	}
}

func TestCTVolumeEMA(t *testing.T) {
	ct := NewCTVolume(3, "ema")
	var out CTVolumeOutput
	for _, v := range []float64{3, 6, 9} {
		out = ct.Update(10, 11, 9, 10, v)
	}
	if !out.Ready {
		t.Fatal("volume EMA should be ready")
	}
	if !almostEqual(out.VolumeMA, 6) {
		t.Fatalf("volume EMA seed=%v want 6", out.VolumeMA)
	}
	if !almostEqual(out.PriceEMA, 10) || !out.PriceEMAReady {
		t.Fatalf("price EMA=%v ready=%v want 10 ready", out.PriceEMA, out.PriceEMAReady)
	}
	if out.PricePosition != "EQUAL" {
		t.Fatalf("price position=%s want EQUAL", out.PricePosition)
	}
}

func TestExtremeZone(t *testing.T) {
	cases := []struct {
		value       float64
		sensitivity string
		want        string
	}{
		{19.9, "regular", ""},
		{20, "regular", "POSITIVE"},
		{25, "regular", "POSITIVE"},
		{30, "regular", "POSITIVE"},
		{30.1, "regular", ""},
		{-20, "regular", "NEGATIVE"},
		{-30, "regular", "NEGATIVE"},
		{-30.1, "regular", ""},
		{30, "high", ""},
		{30.1, "high", "POSITIVE"},
		{-30, "high", ""},
		{-30.1, "high", "NEGATIVE"},
	}
	for _, tc := range cases {
		got := ExtremeZone(tc.value, tc.sensitivity, 20, 30, -20, -30)
		if got != tc.want {
			t.Fatalf("ExtremeZone(%v,%s)=%q want %q", tc.value, tc.sensitivity, got, tc.want)
		}
	}
}
