// Package indicators contains faithful Go ports of the supplied Pine Script
// indicators plus the small primitives they depend on.
package indicators

import (
	"math"
	"strings"
)

const (
	ColorGreen   = "green"
	ColorRed     = "red"
	ColorNeutral = "neutral"
)

// RSI is Wilder's RSI with Pine Script's SMA seeding of the first average
// gain/loss. Pine's ta.rsi is equivalent to RMA(gain)/RMA(loss).
type RSI struct {
	length    int
	prev      float64
	hasPrev   bool
	gainSum   float64
	lossSum   float64
	seedCount int
	avgGain   float64
	avgLoss   float64
	ready     bool
}

func NewRSI(length int) *RSI {
	if length < 1 {
		length = 1
	}
	return &RSI{length: length}
}

func (r *RSI) Update(value float64) (float64, bool) {
	if !r.hasPrev {
		r.prev = value
		r.hasPrev = true
		return 0, false
	}
	change := value - r.prev
	r.prev = value
	gain, loss := 0.0, 0.0
	if change > 0 {
		gain = change
	} else if change < 0 {
		loss = -change
	}

	if !r.ready {
		r.gainSum += gain
		r.lossSum += loss
		r.seedCount++
		if r.seedCount < r.length {
			return 0, false
		}
		r.avgGain = r.gainSum / float64(r.length)
		r.avgLoss = r.lossSum / float64(r.length)
		r.ready = true
		return r.value(), true
	}

	r.avgGain = (r.avgGain*float64(r.length-1) + gain) / float64(r.length)
	r.avgLoss = (r.avgLoss*float64(r.length-1) + loss) / float64(r.length)
	return r.value(), true
}

func (r *RSI) value() float64 {
	if r.avgLoss == 0 {
		if r.avgGain == 0 {
			return 50
		}
		return 100
	}
	if r.avgGain == 0 {
		return 0
	}
	rs := r.avgGain / r.avgLoss
	return 100 - 100/(1+rs)
}

func (r *RSI) Ready() bool { return r.ready }

// EMA implements Pine's ta.ema: alpha = 2/(length+1), seeded by the SMA of the
// first length values.
type EMA struct {
	length    int
	alpha     float64
	seedSum   float64
	seedCount int
	value     float64
	ready     bool
}

func NewEMA(length int) *EMA {
	if length < 1 {
		length = 1
	}
	return &EMA{length: length, alpha: 2 / float64(length+1)}
}

func (e *EMA) Update(v float64) (float64, bool) {
	if !e.ready {
		e.seedSum += v
		e.seedCount++
		if e.seedCount < e.length {
			return 0, false
		}
		e.value = e.seedSum / float64(e.length)
		e.ready = true
		return e.value, true
	}
	e.value = e.alpha*v + (1-e.alpha)*e.value
	return e.value, true
}

func (e *EMA) Ready() bool { return e.ready }

// SMA is a streaming simple moving average.
type SMA struct {
	length int
	buf    []float64
	idx    int
	count  int
	sum    float64
}

func NewSMA(length int) *SMA {
	if length < 1 {
		length = 1
	}
	return &SMA{length: length, buf: make([]float64, length)}
}

func (s *SMA) Update(v float64) (float64, bool) {
	if s.count < s.length {
		s.buf[s.count] = v
		s.sum += v
		s.count++
		if s.count < s.length {
			return 0, false
		}
		return s.sum / float64(s.length), true
	}
	s.sum -= s.buf[s.idx]
	s.sum += v
	s.buf[s.idx] = v
	s.idx = (s.idx + 1) % s.length
	return s.sum / float64(s.length), true
}

func (s *SMA) Ready() bool { return s.count >= s.length }

// HARSI is a direct port of JayRogers' "Heikin Ashi RSI Oscillator".
//
// Source behaviour reproduced here:
//   - zero-median RSI: RSI(source, length) - 50
//   - closeRsi = RSI(close) - 50
//   - openRsi  = previous closeRsi (nz fallback to current)
//   - highRsi  = max(RSI(high)-50, RSI(low)-50)
//   - lowRsi   = min(RSI(high)-50, RSI(low)-50)
//   - HA close = (openRsi + highRsi + lowRsi + closeRsi) / 4
//   - HA open  = (openRsi + closeRsi)/2 for the first `smoothing` RSI-ready
//     bars, otherwise (prevOpen*smoothing + prevClose)/(smoothing+1)
//   - body colour = close > open ? green : red (doji is red, as in source)
type HARSI struct {
	rsiClose *RSI
	rsiHigh  *RSI
	rsiLow   *RSI

	smoothing int
	// bars counts every bar fed to Update, ready or not. Pine evaluates
	// `na(_open[smoothing])` against the bar index, not against RSI readiness:
	// `_open[1]` exists from the second bar onwards, and `_open[smoothing]`
	// exists from bar `smoothing + 1` onwards. The seed formula therefore stays
	// in force for the first `smoothing` bars of the series (see docs).
	bars int64

	prevCloseRSI float64
	hasPrevClose bool
	prevOpen     float64
	prevClose    float64
	prevHigh     float64
	prevLow      float64
	hasPrevBar   bool

	last HARSIOutput
}

type HARSIOutput struct {
	Ready      bool    `json:"ready"`
	Open       float64 `json:"open"`
	High       float64 `json:"high"`
	Low        float64 `json:"low"`
	Close      float64 `json:"close"`
	RSI        float64 `json:"rsi"`    // zero-median RSI of close
	RawRSI     float64 `json:"rawRsi"` // conventional 0..100 RSI of close
	Color      string  `json:"color"`
	Oscillator float64 `json:"oscillator"` // same scale as Close
}

func NewHARSI(length, smoothing int) *HARSI {
	if smoothing < 1 {
		smoothing = 1
	}
	return &HARSI{
		rsiClose:  NewRSI(length),
		rsiHigh:   NewRSI(length),
		rsiLow:    NewRSI(length),
		smoothing: smoothing,
	}
}

func (h *HARSI) Update(high, low, close float64) HARSIOutput {
	closeRSI, okC := h.rsiClose.Update(close)
	highRSI, okH := h.rsiHigh.Update(high)
	lowRSI, okL := h.rsiLow.Update(low)
	if !okC || !okH || !okL {
		h.last = HARSIOutput{Ready: false, Color: ColorRed}
		return h.last
	}

	zClose := closeRSI - 50
	zHighRaw := highRSI - 50
	zLowRaw := lowRSI - 50
	zHigh := math.Max(zHighRaw, zLowRaw)
	zLow := math.Min(zHighRaw, zLowRaw)

	openRSI := zClose
	if h.hasPrevClose {
		openRSI = h.prevCloseRSI
	}

	haClose := (openRSI + zHigh + zLow + zClose) / 4

	var haOpen float64
	if h.bars < int64(h.smoothing) {
		haOpen = (openRSI + zClose) / 2
	} else {
		haOpen = (h.prevOpen*float64(h.smoothing) + h.prevClose) / float64(h.smoothing+1)
	}

	haHigh := math.Max(zHigh, math.Max(haOpen, haClose))
	haLow := math.Min(zLow, math.Min(haOpen, haClose))

	color := CandleDirection(haOpen, haClose)

	h.prevCloseRSI = zClose
	h.hasPrevClose = true
	h.prevOpen = haOpen
	h.prevClose = haClose
	h.prevHigh = haHigh
	h.prevLow = haLow
	h.hasPrevBar = true
	h.bars++

	h.last = HARSIOutput{
		Ready:      true,
		Open:       haOpen,
		High:       haHigh,
		Low:        haLow,
		Close:      haClose,
		RSI:        zClose,
		RawRSI:     closeRSI,
		Color:      color,
		Oscillator: haClose,
	}
	return h.last
}

func (h *HARSI) Last() HARSIOutput { return h.last }

// CTVolume ports the supplied "Custom Volume MA" Pine script.
//
// Source behaviour reproduced here:
//   - candle colour: close >= open ? up/green : down/red
//   - volume MA: SMA or EMA of volume (the source exposes both, SMA default)
//
// The supplied source does not contain a price EMA. The algorithm's entry
// confirmation needs one, so CTVolume additionally exposes EMA(close, maLength)
// and the price position relative to it. This is documented in docs/ALGORITHM.md.
type CTVolume struct {
	maType   string
	length   int
	volSMA   *SMA
	volEMA   *EMA
	priceEMA *EMA

	last CTVolumeOutput
}

type CTVolumeOutput struct {
	Ready         bool    `json:"ready"`
	Volume        float64 `json:"volume"`
	VolumeMA      float64 `json:"volumeMa"`
	CandleColor   string  `json:"candleColor"`
	PriceEMA      float64 `json:"priceEma"`
	PriceEMAReady bool    `json:"priceEmaReady"`
	PricePosition string  `json:"pricePosition"` // ABOVE | BELOW | EQUAL
	VolumeAboveMA bool    `json:"volumeAboveMa"`

	// The exact source values this output was computed from, so a caller can
	// render the CT Volume comparison (A = close, B = open) from the same candle
	// that produced the indicator instead of from a different snapshot.
	SourceOpen   float64 `json:"sourceOpen"`
	SourceHigh   float64 `json:"sourceHigh"`
	SourceLow    float64 `json:"sourceLow"`
	SourceClose  float64 `json:"sourceClose"`
	SourceVolume float64 `json:"sourceVolume"`
}

// PricePosition classifies a price against an EMA at full internal precision.
// It is the single definition used by the indicator, the live snapshot and the
// strategy, so the UI and the engine can never disagree.
//
// Above: price > EMA, Below: price < EMA, Equal: price == EMA.
func PricePosition(price, ema float64) string {
	switch {
	case price > ema:
		return "ABOVE"
	case price < ema:
		return "BELOW"
	default:
		return "EQUAL"
	}
}

func NewCTVolume(maLength int, maType string) *CTVolume {
	if maLength < 1 {
		maLength = 1
	}
	maType = strings.ToUpper(strings.TrimSpace(maType))
	if maType != "EMA" {
		maType = "SMA"
	}
	return &CTVolume{
		maType:   maType,
		length:   maLength,
		volSMA:   NewSMA(maLength),
		volEMA:   NewEMA(maLength),
		priceEMA: NewEMA(maLength),
	}
}

func (c *CTVolume) Update(open, high, low, close, volume float64) CTVolumeOutput {
	color := CandleDirectionCT(open, close)

	var ma float64
	var ready bool
	if c.maType == "EMA" {
		ma, ready = c.volEMA.Update(volume)
	} else {
		ma, ready = c.volSMA.Update(volume)
	}
	priceEMA, priceReady := c.priceEMA.Update(close)

	position := "EQUAL"
	if priceReady {
		position = PricePosition(close, priceEMA)
	}

	c.last = CTVolumeOutput{
		Ready:         ready,
		Volume:        volume,
		VolumeMA:      ma,
		CandleColor:   color,
		PriceEMA:      priceEMA,
		PriceEMAReady: priceReady,
		PricePosition: position,
		VolumeAboveMA: ready && volume >= ma,
		SourceOpen:    open,
		SourceHigh:    high,
		SourceLow:     low,
		SourceClose:   close,
		SourceVolume:  volume,
	}
	return c.last
}

func (c *CTVolume) Last() CTVolumeOutput { return c.last }

// ExtremeZone classifies a value against the configured sensitivity bands. It
// is used for display and for the "opposite extreme" invalidation check.
// Clone returns a deep copy of the RSI state.
func (r *RSI) Clone() *RSI { c := *r; return &c }

// Clone returns a deep copy of the EMA state.
func (e *EMA) Clone() *EMA { c := *e; return &c }

// Clone returns a deep copy of the SMA state, including its ring buffer.
func (s *SMA) Clone() *SMA {
	c := *s
	c.buf = append([]float64(nil), s.buf...)
	return &c
}

// Clone returns a deep copy of the HARSI state. The live manager uses a clone to
// evaluate provisional (intrabar) oscillator values without mutating confirmed
// candle state.
func (h *HARSI) Clone() *HARSI {
	c := *h
	c.rsiClose = h.rsiClose.Clone()
	c.rsiHigh = h.rsiHigh.Clone()
	c.rsiLow = h.rsiLow.Clone()
	return &c
}

// Clone returns a deep copy of the CT Volume state.
func (c *CTVolume) Clone() *CTVolume {
	out := *c
	out.volSMA = c.volSMA.Clone()
	out.volEMA = c.volEMA.Clone()
	out.priceEMA = c.priceEMA.Clone()
	return &out
}

func ExtremeZone(value float64, sensitivity string, upperBand, upperExtreme, lowerBand, lowerExtreme float64) string {
	if strings.EqualFold(sensitivity, "high") {
		if value > upperExtreme {
			return "POSITIVE"
		}
		if value < lowerExtreme {
			return "NEGATIVE"
		}
		return ""
	}
	if value >= upperBand && value <= upperExtreme {
		return "POSITIVE"
	}
	if value <= lowerBand && value >= lowerExtreme {
		return "NEGATIVE"
	}
	return ""
}

// CandleDirection classifies a HARSI candle. The source colours the body with
// `C > O ? up : down`, so an exact doji is drawn with the bearish colour; we
// additionally expose it as `neutral` so the UI can render it distinctly while
// the strategy keeps the source's bearish (non-bullish) treatment.
//
// HARSI direction is derived only from HARSI open/close. It is never taken from
// the CT Volume candle colour.
func CandleDirection(open, close float64) string {
	switch {
	case close > open:
		return ColorGreen
	case close < open:
		return ColorRed
	default:
		return ColorNeutral
	}
}

// CandleDirectionCT classifies a CT Volume candle exactly as the source does:
// `close >= open` is bullish, otherwise bearish. A doji counts as bullish here,
// which is the opposite convention to HARSI — the two must never be shared.
func CandleDirectionCT(open, close float64) string {
	if close >= open {
		return ColorGreen
	}
	return ColorRed
}
