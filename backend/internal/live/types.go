package live

import (
	"time"

	"github.com/signal-platform/backend/internal/domain"
)

type IndicatorSnapshot struct {
	Ready         bool    `json:"ready"`
	HARSIOpen     float64 `json:"harsiOpen"`
	HARSIClose    float64 `json:"harsiClose"`
	HARSIRSI      float64 `json:"harsiRsi"`
	HARSIRawRSI   float64 `json:"harsiRawRsi"`
	HARSIColor    string  `json:"harsiColor"`
	Oscillator    float64 `json:"oscillator"`
	ExtremeZone   string  `json:"extremeZone"`
	CTVolume      float64 `json:"ctVolume"`
	CTVolumeMA    float64 `json:"ctVolumeMa"`
	CTMAReady     bool    `json:"ctMaReady"`
	CTColor       string  `json:"ctColor"`
	PriceEMA      float64 `json:"priceEma"`
	PriceEMAReady bool    `json:"priceEmaReady"`
	PricePosition string  `json:"pricePosition"`
	VolumeAboveMA bool    `json:"volumeAboveMa"`

	// CT Volume's own two terms. They are deliberately separate from the
	// price/EMA comparison: "A" is the CT volume candle direction and "B" is the
	// price-versus-EMA state, and neither may be derived from the other.
	CTVolumeA        float64 `json:"ctVolumeA"`
	CTVolumeB        float64 `json:"ctVolumeB"`
	CTVolumeRelation string  `json:"ctVolumeRelation"`
	CTSourceOpen     float64 `json:"ctSourceOpen"`
	CTSourceClose    float64 `json:"ctSourceClose"`
	CTSourceVolume   float64 `json:"ctSourceVolume"`
}

// ForwardOnlyInfo tells the UI which session owns a stream and from which
// boundary new signals may be generated. It makes the forward-only policy
// visible instead of implicit.
type ForwardOnlyInfo struct {
	SessionID               string     `json:"sessionId"`
	GenerationMode          string     `json:"generationMode"`
	Ready                   bool       `json:"ready"`
	Phase                   string     `json:"phase"`
	ReadyAt                 *time.Time `json:"readyAt,omitempty"`
	SignalFrom              *time.Time `json:"signalStartAt,omitempty"`
	FirstEligibleCandleOpen *time.Time `json:"firstEligibleCandleOpen,omitempty"`
	WarmupCandles           int        `json:"warmupCandles"`
	AwaitingFirstCandle     bool       `json:"awaitingFirstCandle"`
	RecoveredSignalID       string     `json:"recoveredSignalId,omitempty"`
}

type ExitPending struct {
	Since         time.Time `json:"since"`
	Price         float64   `json:"price"`
	CandleColor   string    `json:"candleColor"`
	ExpectedColor string    `json:"expectedColor"`
	Message       string    `json:"message"`
}

type Snapshot struct {
	Exchange     string                     `json:"exchange"`
	Symbol       string                     `json:"symbol"`
	Timeframe    string                     `json:"timeframe"`
	Price        float64                    `json:"price"`
	Change24hPct float64                    `json:"change24hPct"`
	High24h      float64                    `json:"high24h"`
	Low24h       float64                    `json:"low24h"`
	Volume24h    float64                    `json:"volume24h"`
	MarketTime   time.Time                  `json:"marketTime"`
	Market       domain.MarketPriceSnapshot `json:"market"`
	MarketStale  bool                       `json:"marketStale"`
	UpdateID     string                     `json:"updateId"`
	// CalculationMode is the global mode that produced Indicators:
	// "candle_close" (confirmed candles only) or "realtime" (forming candle).
	CalculationMode string `json:"calculationMode"`
	// Provisional is true when Indicators and the price-dependent values were
	// calculated from the still-forming candle (real-time mode).
	Provisional bool `json:"provisional"`
	// CalculatedAt is the instant the published indicator values were computed,
	// so a client can tell a stale panel from a fresh one.
	CalculatedAt time.Time `json:"calculatedAt"`
	// Comparison exposes the price-versus-EMA(ctMaLength) comparison that the
	// entry-confirmation rule uses, with the exact inputs and a shared version
	// stamp, so a mismatch can be diagnosed without guessing.
	Comparison *PriceComparison `json:"comparison,omitempty"`
	// ProvisionalState is the raw forming-candle state in real-time mode.
	ProvisionalState *ProvisionalState `json:"provisionalState,omitempty"`

	LastClosedCandle *domain.Candle     `json:"lastClosedCandle,omitempty"`
	OpenCandle       *domain.Candle     `json:"openCandle,omitempty"`
	Indicators       IndicatorSnapshot  `json:"indicators"`
	State            domain.SignalState `json:"state"`
	Direction        string             `json:"direction,omitempty"`
	Current          *domain.Signal     `json:"current,omitempty"`
	Active           *domain.Signal     `json:"active,omitempty"`
	RecentSignals    []domain.Signal    `json:"recentSignals"`
	// DevelopingSetups are detections in progress, shown separately from the
	// active trade: an open trade never blocks a new opposite setup.
	DevelopingSetups []domain.Setup   `json:"developingSetups"`
	ExitPending      *ExitPending     `json:"exitPending,omitempty"`
	ForwardOnly      *ForwardOnlyInfo `json:"forwardOnly,omitempty"`
	Error            string           `json:"error,omitempty"`
	UpdatedAt        time.Time        `json:"updatedAt"`
}

// PriceComparison is the authoritative price-versus-EMA comparison. Both the
// indicator panel and the strategy read these values; Version changes whenever
// either input changes, so a client can drop a mixed frame.
type PriceComparison struct {
	Price     float64   `json:"price"`
	EMA       float64   `json:"ema"`
	EMAReady  bool      `json:"emaReady"`
	Result    string    `json:"result"`
	Delta     float64   `json:"delta"`
	DeltaPct  float64   `json:"deltaPct"`
	Symbol    string    `json:"symbol"`
	Timeframe string    `json:"timeframe"`
	Mode      string    `json:"mode"`
	PriceTime time.Time `json:"priceTime"`
	Version   string    `json:"version"`

	// Calculation provenance, so a UI/user can tell a stale price from a
	// different data source.
	//
	// PriceSource is "market" when the latest trade drove the comparison and
	// "candle" when no live price was known and the last closed candle's close
	// was used instead.
	PriceSource string `json:"priceSource"`
	// CandleOpenTime identifies the market-data event the EMA was updated on:
	// the forming candle in real-time mode, the last closed candle otherwise.
	CandleOpenTime time.Time `json:"candleOpenTime"`
	// CTVolumeA/B mirror the CT Volume terms from the same snapshot, so the two
	// comparisons can be read side by side without mixing sources.
	CTVolumeA        float64 `json:"ctVolumeA"`
	CTVolumeB        float64 `json:"ctVolumeB"`
	CTVolumeRelation string  `json:"ctVolumeRelation"`
	CTColor          string  `json:"ctColor"`
	// CalculatedAt is when this comparison was computed.
	CalculatedAt time.Time `json:"calculatedAt"`
	// Exchange names the market the price came from.
	Exchange string `json:"exchange"`
}

// ProvisionalState describes the currently forming candle and the calculation
// that produced the published real-time indicator values.
type ProvisionalState struct {
	Candle       domain.Candle `json:"candle"`
	Mode         string        `json:"mode"`
	CalculatedAt time.Time     `json:"calculatedAt"`
	Version      string        `json:"version"`
	Price        float64       `json:"price"`
}

type streamTask struct {
	exchange  string
	symbol    string
	timeframe string
}

// RefreshStreamResult reports the outcome of one stream within a manual refresh
// cycle. All streams in a report share the same UpdateID.
type RefreshStreamResult struct {
	Exchange   string    `json:"exchange"`
	Symbol     string    `json:"symbol"`
	Timeframe  string    `json:"timeframe"`
	Price      float64   `json:"price"`
	UpdateID   string    `json:"updateId"`
	MarketTime time.Time `json:"marketTime"`
	Error      string    `json:"error,omitempty"`
}

// RefreshReport is returned by a full application-wide refresh. It records the
// single refresh cycle id, timing, per-stream results and snapshots so the
// frontend can replace all sections from one consistent cycle.
type RefreshReport struct {
	UpdateID      string                `json:"updateId"`
	StartedAt     time.Time             `json:"startedAt"`
	CompletedAt   time.Time             `json:"completedAt"`
	DurationMs    int64                 `json:"durationMs"`
	Streams       []RefreshStreamResult `json:"streams"`
	Errors        []string              `json:"errors"`
	SnapshotCount int                   `json:"snapshotCount"`
}
