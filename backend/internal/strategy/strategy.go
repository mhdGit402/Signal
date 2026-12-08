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
