package strategy

import (
	"github.com/signal-platform/backend/internal/algorithm"
	"github.com/signal-platform/backend/internal/domain"
	"github.com/signal-platform/backend/internal/indicators"
)

// IndicatorSet owns the streaming indicator state and yields the pure input
// consumed by the algorithm state machine.
type IndicatorSet struct {
	HARSI *indicators.HARSI
	CT    *indicators.CTVolume
}

type Snapshot struct {
	HARSI indicators.HARSIOutput
	CT    indicators.CTVolumeOutput
}

// WarmupBars is the single definition of how many confirmed candles the
// indicators need before their values are converged. The live manager and the
// backtester both use it, so the two paths cannot drift apart.
//
// RSI (Wilder) and the HARSI open recursion are both exponentially weighted:
// the HARSI open `(prevOpen*smoothing + prevClose)/(smoothing+1)` halves its
// residual error every ~smoothing/ln2 bars, so the requirement grows with the
// smoothing factor and is not a small constant.
func WarmupBars(cfg domain.AlgoConfig) int {
	need := cfg.RSILength + cfg.OpenSmoothing + cfg.CTMALength + 100
	// Ten times the smoothing half-life, with a floor that comfortably covers
	// the default settings.
	converged := cfg.OpenSmoothing*15 + 4*cfg.RSILength + cfg.CTMALength + 200
	if converged > need {
		need = converged
	}
	if need < 300 {
		need = 300
	}
	return need
}

func NewIndicatorSet(cfg domain.AlgoConfig) *IndicatorSet {
	return &IndicatorSet{
		HARSI: indicators.NewHARSI(cfg.RSILength, cfg.OpenSmoothing),
		CT:    indicators.NewCTVolume(cfg.CTMALength, cfg.CTMAType),
	}
}

func (s *IndicatorSet) Update(c domain.Candle) Snapshot {
	h := s.HARSI.Update(c.High, c.Low, c.Close)
	ct := s.CT.Update(c.Open, c.High, c.Low, c.Close, c.Volume)
	return Snapshot{HARSI: h, CT: ct}
}

// Preview computes indicators for an incomplete candle without mutating the
// confirmed-candle state. It is used only for intrabar display and the
// real-time extreme exit rule; entry and regular-exit rules keep using
// confirmed candles exclusively.
func (s *IndicatorSet) Preview(c domain.Candle) Snapshot {
	h := s.HARSI.Clone().Update(c.High, c.Low, c.Close)
	ct := s.CT.Clone().Update(c.Open, c.High, c.Low, c.Close, c.Volume)
	return Snapshot{HARSI: h, CT: ct}
}

// Clone returns a deep copy of the indicator set. It is used to replay a
// confirmed candle a second time (for an entry-gate check) without disturbing
// the authoritative indicator state.
func (s *IndicatorSet) Clone() *IndicatorSet {
	return &IndicatorSet{HARSI: s.HARSI.Clone(), CT: s.CT.Clone()}
}

func InputFrom(c domain.Candle, snap Snapshot) algorithm.Input {
	return algorithm.Input{
		Candle:     c,
		Ready:      snap.HARSI.Ready,
		HARSIOpen:  snap.HARSI.Open,
		HARSIClose: snap.HARSI.Close,
		HARSIRSI:   snap.HARSI.RSI,
		HARSIColor: snap.HARSI.Color,
		CTColor:    snap.CT.CandleColor,
		PriceEMA:   snap.CT.PriceEMA,
		EMAReady:   snap.CT.PriceEMAReady,
	}
}
