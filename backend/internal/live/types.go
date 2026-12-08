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
}

type ExitPending struct {
	Since         time.Time `json:"since"`
	Price         float64   `json:"price"`
	CandleColor   string    `json:"candleColor"`
	ExpectedColor string    `json:"expectedColor"`
	Message       string    `json:"message"`
}

type Snapshot struct {
	Exchange         string                     `json:"exchange"`
	Symbol           string                     `json:"symbol"`
	Timeframe        string                     `json:"timeframe"`
	Price            float64                    `json:"price"`
	Change24hPct     float64                    `json:"change24hPct"`
	High24h          float64                    `json:"high24h"`
	Low24h           float64                    `json:"low24h"`
	Volume24h        float64                    `json:"volume24h"`
	MarketTime       time.Time                  `json:"marketTime"`
	Market           domain.MarketPriceSnapshot `json:"market"`
	MarketStale      bool                       `json:"marketStale"`
	UpdateID         string                     `json:"updateId"`
	LastClosedCandle *domain.Candle             `json:"lastClosedCandle,omitempty"`
	OpenCandle       *domain.Candle             `json:"openCandle,omitempty"`
	Indicators       IndicatorSnapshot          `json:"indicators"`
	State            domain.SignalState         `json:"state"`
	Direction        string                     `json:"direction,omitempty"`
	Current          *domain.Signal             `json:"current,omitempty"`
	Active           *domain.Signal             `json:"active,omitempty"`
	RecentSignals    []domain.Signal            `json:"recentSignals"`
	ExitPending      *ExitPending               `json:"exitPending,omitempty"`
	Error            string                     `json:"error,omitempty"`
	UpdatedAt        time.Time                  `json:"updatedAt"`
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
