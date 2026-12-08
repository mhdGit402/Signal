package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	Timeframe1m  = "1m"
	Timeframe5m  = "5m"
	Timeframe15m = "15m"

	EntrySensitivityRegular = "regular"
	EntrySensitivityHigh    = "high"

	ExitSensitivityRegular = "regular"
	ExitSensitivityExtreme = "extreme"

	CapitalModeCompound    = "compound"
	CapitalModeIndependent = "independent"

	DataModeCandleClose = "candle_close"
	DataModeRealTime    = "realtime"

	// GenerationModeForward marks a signal produced live by this application
	// after its signal-generation boundary. GenerationModeLegacy marks rows that
	// predate the forward-only policy; they are preserved but never presented as
	// forward-only history.
	// Exit trigger sources, recorded on the signal so a detection failure can be
	// told apart from a persistence or UI failure.
	ExitTriggerIntrabar    = "intrabar"
	ExitTriggerCandleClose = "candle_close"

	// ExitReasonOppositeExtremeTouched is the reason recorded when an extreme
	// exit sensitivity trade is closed by the opposite-extreme rule.
	ExitReasonOppositeExtremeTouched = "OPPOSITE_EXTREME_TOUCHED"

	GenerationModeForward = "forward"
	GenerationModeLegacy  = "legacy"

	// DefaultSignalBoundarySkew is how far before the engine readiness moment a
	// confirmed candle may close and still count as qualifying. It absorbs
	// exchange clock skew of a few seconds without letting a candle that was
	// already complete during startup qualify.
	DefaultSignalBoundarySkew = 2 * time.Second

	// SignalHistoryScopeForward is the default history scope: genuine forward-only
	// signals from the running application session.
	SignalHistoryScopeForward = "forward"
	// SignalHistoryScopeAll returns every signal, including rows recovered from
	// an earlier session or recorded before the forward-only policy.
	SignalHistoryScopeAll = "all"
	// SignalHistoryScopeLegacy returns only rows that predate forward-only mode.
	SignalHistoryScopeLegacy = "legacy"
)

var SupportedTimeframes = []string{Timeframe1m, Timeframe5m, Timeframe15m}

func TimeframeDuration(tf string) (time.Duration, error) {
	switch tf {
	case Timeframe1m:
		return time.Minute, nil
	case Timeframe5m:
		return 5 * time.Minute, nil
	case Timeframe15m:
		return 15 * time.Minute, nil
	}
	return 0, fmt.Errorf("unsupported timeframe %q", tf)
}

func ValidTimeframe(tf string) bool {
	_, err := TimeframeDuration(tf)
	return err == nil
}

type Candle struct {
	Exchange  string    `json:"exchange"`
	Symbol    string    `json:"symbol"`
	Timeframe string    `json:"timeframe"`
	OpenTime  time.Time `json:"openTime"`
	CloseTime time.Time `json:"closeTime"`
	Open      float64   `json:"open"`
	High      float64   `json:"high"`
	Low       float64   `json:"low"`
	Close     float64   `json:"close"`
	Volume    float64   `json:"volume"`
	Closed    bool      `json:"closed"`
}

func (c Candle) IsClosed(now time.Time) bool {
	return c.Closed && !c.CloseTime.After(now)
}

type Ticker struct {
	Exchange     string    `json:"exchange"`
	Symbol       string    `json:"symbol"`
	Price        float64   `json:"price"`
	Change24hPct float64   `json:"change24hPct"`
	High24h      float64   `json:"high24h"`
	Low24h       float64   `json:"low24h"`
	Volume24h    float64   `json:"volume24h"`
	Time         time.Time `json:"time"`
}

// MarketPriceSnapshot is the authoritative, per-symbol latest-price state. It
// is persisted so a restart can recover the last known price before the first
// exchange event arrives.
type MarketPriceSnapshot struct {
	Exchange         string    `json:"exchange"`
	Symbol           string    `json:"symbol"`
	Price            float64   `json:"price"`
	Change24hPct     float64   `json:"change24hPct"`
	High24h          float64   `json:"high24h"`
	Low24h           float64   `json:"low24h"`
	Volume24h        float64   `json:"volume24h"`
	MarketTime       time.Time `json:"marketTime"`
	Source           string    `json:"source"`
	Sequence         int64     `json:"sequence"`
	Connected        bool      `json:"connected"`
	ConnectionStatus string    `json:"connectionStatus"`
	LastEventAt      time.Time `json:"lastEventAt"`
	UpdateID         string    `json:"updateId"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

type Exchange struct {
	ID        uuid.UUID      `json:"id"`
	Code      string         `json:"code"`
	Name      string         `json:"name"`
	Enabled   bool           `json:"enabled"`
	Metadata  map[string]any `json:"metadata,omitempty"`
	CreatedAt time.Time      `json:"createdAt"`
	UpdatedAt time.Time      `json:"updatedAt"`
}

type TradingPair struct {
	ID         uuid.UUID `json:"id"`
	Symbol     string    `json:"symbol"`
	BaseAsset  string    `json:"baseAsset"`
	QuoteAsset string    `json:"quoteAsset"`
	Enabled    bool      `json:"enabled"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

type LiveConfig struct {
	Exchange         string    `json:"exchange"`
	Symbol           string    `json:"symbol"`
	Timeframes       []string  `json:"timeframes"`
	EntrySensitivity string    `json:"entrySensitivity"`
	ExitSensitivity  string    `json:"exitSensitivity"`
	RSILength        int       `json:"rsiLength"`
	OpenSmoothing    int       `json:"openSmoothing"`
	CTMALength       int       `json:"ctMaLength"`
	CTMAType         string    `json:"ctMaType"`
	DataMode         string    `json:"dataMode"`
	UpperBand        float64   `json:"upperBand"`
	UpperExtreme     float64   `json:"upperExtreme"`
	LowerBand        float64   `json:"lowerBand"`
	LowerExtreme     float64   `json:"lowerExtreme"`
	Capital          float64   `json:"capital"`
	Leverage         float64   `json:"leverage"`
	FeeRate          float64   `json:"feeRate"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

type BacktestConfig struct {
	InitialCapital   float64 `json:"initialCapital"`
	Symbol           string  `json:"symbol"`
	Exchange         string  `json:"exchange"`
	EntrySensitivity string  `json:"entrySensitivity"`
	ExitSensitivity  string  `json:"exitSensitivity"`
	CapitalMode      string  `json:"capitalMode"`
	Timeframe        string  `json:"timeframe"`
	StartTime        string  `json:"startTime"`
	EndTime          string  `json:"endTime"`
	Timezone         string  `json:"timezone"`
	Leverage         float64 `json:"leverage"`
	FeeRate          float64 `json:"feeRate"`
	CTMALength       int     `json:"ctMaLength"`
	RSILength        int     `json:"rsiLength"`
	OpenSmoothing    int     `json:"openSmoothing"`
	// DataMode selects the calculation mode for the run. It defaults to the
	// candle-close mode; real-time runs are reported as approximate because a
	// historical period has no intrabar ticks.
	DataMode string `json:"dataMode"`
}

type AlgoConfig struct {
	EntrySensitivity string
	ExitSensitivity  string
	RSILength        int
	OpenSmoothing    int
	CTMALength       int
	CTMAType         string
	UpperBand        float64
	UpperExtreme     float64
	LowerBand        float64
	LowerExtreme     float64
	Capital          float64
	Leverage         float64
	FeeRate          float64
}

func LiveConfigToAlgo(c LiveConfig) AlgoConfig {
	return AlgoConfig{
		EntrySensitivity: c.EntrySensitivity,
		ExitSensitivity:  c.ExitSensitivity,
		RSILength:        c.RSILength,
		OpenSmoothing:    c.OpenSmoothing,
		CTMALength:       c.CTMALength,
		CTMAType:         c.CTMAType,
		UpperBand:        c.UpperBand,
		UpperExtreme:     c.UpperExtreme,
		LowerBand:        c.LowerBand,
		LowerExtreme:     c.LowerExtreme,
		Capital:          c.Capital,
		Leverage:         c.Leverage,
		FeeRate:          c.FeeRate,
	}
}

func NormalizeSensitivity(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func ValidEntrySensitivity(value string) bool {
	return value == EntrySensitivityRegular || value == EntrySensitivityHigh
}

func ValidExitSensitivity(value string) bool {
	return value == ExitSensitivityRegular || value == ExitSensitivityExtreme
}

func ValidCapitalMode(value string) bool {
	return value == CapitalModeCompound || value == CapitalModeIndependent
}

func (c AlgoConfig) Validate() error {
	if !ValidEntrySensitivity(c.EntrySensitivity) {
		return errors.New("entrySensitivity must be regular or high")
	}
	if !ValidExitSensitivity(c.ExitSensitivity) {
		return errors.New("exitSensitivity must be regular or extreme")
	}
	if c.RSILength < 2 || c.RSILength > 200 {
		return errors.New("rsiLength must be between 2 and 200")
	}
	if c.OpenSmoothing < 1 || c.OpenSmoothing > 100 {
		return errors.New("openSmoothing must be between 1 and 100")
	}
	if c.CTMALength < 2 || c.CTMALength > 500 {
		return errors.New("ctMaLength must be between 2 and 500")
	}
	if c.UpperBand <= 0 || c.UpperExtreme <= 0 || c.LowerBand >= 0 || c.LowerExtreme >= 0 {
		return errors.New("extreme bands must straddle zero")
	}
	if c.UpperBand >= c.UpperExtreme {
		return errors.New("upperBand must be less than upperExtreme")
	}
	if c.LowerExtreme >= c.LowerBand {
		return errors.New("lowerExtreme must be less than lowerBand")
	}
	if c.Capital <= 0 {
		return errors.New("capital must be greater than zero")
	}
	if c.Leverage < 1 || c.Leverage > 125 {
		return errors.New("leverage must be between 1 and 125")
	}
	if c.FeeRate < 0 || c.FeeRate > 0.1 {
		return errors.New("feeRate must be between 0 and 0.1")
	}
	return nil
}

func (c *LiveConfig) Validate() error {
	c.EntrySensitivity = NormalizeSensitivity(c.EntrySensitivity)
	c.ExitSensitivity = NormalizeSensitivity(c.ExitSensitivity)
	if c.ExitSensitivity == "" {
		c.ExitSensitivity = ExitSensitivityRegular
	}
	c.CTMAType = strings.ToUpper(strings.TrimSpace(c.CTMAType))
	algo := LiveConfigToAlgo(*c)
	if err := algo.Validate(); err != nil {
		return err
	}
	if c.Exchange == "" {
		return errors.New("exchange is required")
	}
	if c.Symbol == "" {
		return errors.New("symbol is required")
	}
	if len(c.Timeframes) == 0 {
		return errors.New("at least one timeframe is required")
	}
	seen := map[string]bool{}
	for _, tf := range c.Timeframes {
		if !ValidTimeframe(tf) {
			return fmt.Errorf("unsupported timeframe %q", tf)
		}
		if seen[tf] {
			return fmt.Errorf("duplicate timeframe %q", tf)
		}
		seen[tf] = true
	}
	if c.DataMode == "" {
		c.DataMode = DataModeCandleClose
	}
	if c.DataMode != DataModeCandleClose && c.DataMode != DataModeRealTime {
		return fmt.Errorf("data mode must be %q or %q", DataModeCandleClose, DataModeRealTime)
	}
	if c.CTMAType == "" {
		c.CTMAType = "SMA"
	}
	if c.CTMAType != "SMA" && c.CTMAType != "EMA" {
		return errors.New("ctMaType must be SMA or EMA")
	}
	return nil
}

func (c *BacktestConfig) Validate() error {
	c.DataMode = strings.TrimSpace(strings.ToLower(c.DataMode))
	if c.DataMode == "" {
		c.DataMode = DataModeCandleClose
	}
	if c.DataMode != DataModeCandleClose && c.DataMode != DataModeRealTime {
		return fmt.Errorf("data mode must be %q or %q", DataModeCandleClose, DataModeRealTime)
	}
	c.EntrySensitivity = NormalizeSensitivity(c.EntrySensitivity)
	c.ExitSensitivity = NormalizeSensitivity(c.ExitSensitivity)
	if c.ExitSensitivity == "" {
		c.ExitSensitivity = ExitSensitivityRegular
	}
	c.CapitalMode = strings.ToLower(strings.TrimSpace(c.CapitalMode))
	if c.CapitalMode == "" {
		c.CapitalMode = CapitalModeCompound
	}
	if !ValidCapitalMode(c.CapitalMode) {
		return errors.New("capitalMode must be compound or independent")
	}
	algo := AlgoConfig{
		EntrySensitivity: c.EntrySensitivity,
		ExitSensitivity:  c.ExitSensitivity,
		RSILength:        c.RSILength,
		OpenSmoothing:    c.OpenSmoothing,
		CTMALength:       c.CTMALength,
		CTMAType:         "SMA",
		UpperBand:        20,
		UpperExtreme:     30,
		LowerBand:        -20,
		LowerExtreme:     -30,
		Capital:          c.InitialCapital,
		Leverage:         c.Leverage,
		FeeRate:          c.FeeRate,
	}
	if err := algo.Validate(); err != nil {
		return err
	}
	if c.Exchange == "" || c.Symbol == "" {
		return errors.New("exchange and symbol are required")
	}
	if !ValidTimeframe(c.Timeframe) {
		return fmt.Errorf("unsupported timeframe %q", c.Timeframe)
	}
	if c.Timezone == "" {
		c.Timezone = "UTC"
	}
	if _, err := time.LoadLocation(c.Timezone); err != nil {
		return fmt.Errorf("invalid timezone %q", c.Timezone)
	}
	return nil
}

func ParseConfigTime(value, timezone string) (time.Time, error) {
	if value == "" {
		return time.Time{}, errors.New("empty datetime")
	}
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid timezone %q: %w", timezone, err)
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
	}
	for _, layout := range layouts {
		var t time.Time
		if strings.Contains(layout, "Z07") {
			t, err = time.Parse(layout, value)
		} else {
			t, err = time.ParseInLocation(layout, value, loc)
		}
		if err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("cannot parse datetime %q", value)
}

type Direction string

const (
	Long  Direction = "LONG"
	Short Direction = "SHORT"
)

func (d Direction) Sign() float64 {
	if d == Long {
		return 1
	}
	return -1
}

type Zone string

const (
	ZonePositive Zone = "POSITIVE"
	ZoneNegative Zone = "NEGATIVE"
)

type SignalStatus string

const (
	StatusExtremeDetected     SignalStatus = "EXTREME_DETECTED"
	StatusWaitingReversal     SignalStatus = "WAITING_REVERSAL"
	StatusWaitingConfirmation SignalStatus = "WAITING_CONFIRMATION"
	StatusConfirmed           SignalStatus = "CONFIRMED"
	StatusActive              SignalStatus = "ACTIVE"
	StatusCompleted           SignalStatus = "COMPLETED"
	StatusInvalidated         SignalStatus = "INVALIDATED"
)

type SignalState string

const (
	StateIdle                     SignalState = "IDLE"
	StateExtremeDetected          SignalState = "EXTREME_DETECTED"
	StateReversalDetected         SignalState = "REVERSAL_DETECTED"
	StateWaitingEntryConfirmation SignalState = "WAITING_ENTRY_CONFIRMATION"
	StateEntryConfirmed           SignalState = "ENTRY_CONFIRMED"
	StateWaitingExitExtreme       SignalState = "WAITING_EXIT_EXTREME"
	StateExitReversalDetected     SignalState = "EXIT_REVERSAL_DETECTED"
	StateCompleted                SignalState = "COMPLETED"
	StateInvalidated              SignalState = "INVALIDATED"
)

// SetupState is the state of a developing setup. A setup is tracked
// independently of any active trade: an open trade never blocks a new
// opposite-direction setup from forming, qualifying and confirming.
//
// The sequence is the strategy's entry sequence, made explicit:
//
//	WAITING_FOR_EXTREME -> EXTREME_REACHED -> WAITING_FOR_COLOR_REVERSAL
//	-> COLOR_REVERSAL_CONFIRMED -> WAITING_FOR_EMA_CONFIRMATION -> ENTRY_CONFIRMED
//
// with INVALIDATED and EXPIRED as terminal states that never confirm.
//
// Conditions are latched: once the extreme is legitimately reached it stays
// reached even if the oscillator later leaves the zone, and once a colour
// reversal is confirmed it stays confirmed while EMA confirmation is awaited.
// Every condition is evaluated against one market-data snapshot, and all of
// them are evaluated in the same pass, so two conditions that become true on
// the same candle still confirm the setup on that candle.
type SetupState string

const (
	SetupWaitingForExtreme       SetupState = "WAITING_FOR_EXTREME"
	SetupExtremeReached          SetupState = "EXTREME_REACHED"
	SetupWaitingForColorReversal SetupState = "WAITING_FOR_COLOR_REVERSAL"
	SetupColorReversalConfirmed  SetupState = "COLOR_REVERSAL_CONFIRMED"
	SetupWaitingForEMA           SetupState = "WAITING_FOR_EMA_CONFIRMATION"
	SetupEntryConfirmed          SetupState = "ENTRY_CONFIRMED"
	SetupInvalidated             SetupState = "INVALIDATED"
	SetupExpired                 SetupState = "EXPIRED"
)

// Terminal reports whether the setup can no longer progress.
func (s SetupState) Terminal() bool {
	return s == SetupInvalidated || s == SetupExpired || s == SetupEntryConfirmed
}

// Setup is a potential new signal developing independently of the active
// trade. It is persisted so a restart restores it instead of regenerating it.
type Setup struct {
	ID               uuid.UUID  `json:"id"`
	Exchange         string     `json:"exchange"`
	Symbol           string     `json:"symbol"`
	Timeframe        string     `json:"timeframe"`
	Direction        Direction  `json:"direction"`
	State            SetupState `json:"state"`
	EntrySensitivity string     `json:"entrySensitivity"`
	ExitSensitivity  string     `json:"exitSensitivity"`

	// Creation and condition timestamps, each with the values observed.
	CreatedAt     time.Time  `json:"createdAt"`
	ExtremeTime   *time.Time `json:"extremeTime,omitempty"`
	ExtremeZone   Zone       `json:"extremeZone,omitempty"`
	ExtremeValue  *float64   `json:"extremeValue,omitempty"`
	ReversalTime  *time.Time `json:"reversalTime,omitempty"`
	ReversalColor string     `json:"reversalColor,omitempty"`
	ReversalValue *float64   `json:"reversalValue,omitempty"`
	EMATime       *time.Time `json:"emaTime,omitempty"`
	EMAPrice      *float64   `json:"emaPrice,omitempty"`
	EMAValue      *float64   `json:"emaValue,omitempty"`

	// CalculationMode records the mode the setup was evaluated under.
	CalculationMode string `json:"calculationMode,omitempty"`
	// SignalID links the confirmed signal back to the setup that produced it.
	SignalID *uuid.UUID `json:"signalId,omitempty"`
	// InvalidationReason explains an INVALIDATED or EXPIRED setup.
	InvalidationReason string `json:"invalidationReason,omitempty"`
	// SourceEventTime is the market event that first created the setup.
	SourceEventTime *time.Time `json:"sourceEventTime,omitempty"`
	SessionID       string     `json:"sessionId,omitempty"`

	UpdatedAt time.Time `json:"updatedAt"`
}

type Signal struct {
	ID               uuid.UUID    `json:"id"`
	Exchange         string       `json:"exchange"`
	Symbol           string       `json:"symbol"`
	Timeframe        string       `json:"timeframe"`
	EntrySensitivity string       `json:"entrySensitivity"`
	ExitSensitivity  string       `json:"exitSensitivity"`
	Direction        Direction    `json:"direction"`
	Status           SignalStatus `json:"status"`
	State            SignalState  `json:"state"`
	ExtremeZone      Zone         `json:"extremeZone"`
	ExtremeValue     float64      `json:"extremeValue"`
	ExtremeTime      time.Time    `json:"extremeTime"`
	ExtremeCandle    *Candle      `json:"extremeCandle,omitempty"`

	ReversalTime   *time.Time `json:"reversalTime,omitempty"`
	ReversalValue  *float64   `json:"reversalValue,omitempty"`
	ReversalCandle *Candle    `json:"reversalCandle,omitempty"`

	EntryTime   *time.Time `json:"entryTime,omitempty"`
	EntryPrice  *float64   `json:"entryPrice,omitempty"`
	EntryCandle *Candle    `json:"entryCandle,omitempty"`

	ExitExtremeTime  *time.Time `json:"exitExtremeTime,omitempty"`
	ExitExtremeValue *float64   `json:"exitExtremeValue,omitempty"`
	ExitReversalTime *time.Time `json:"exitReversalTime,omitempty"`
	ExitTime         *time.Time `json:"exitTime,omitempty"`
	ExitPrice        *float64   `json:"exitPrice,omitempty"`
	ExitCandle       *Candle    `json:"exitCandle,omitempty"`
	ExitReason       string     `json:"exitReason,omitempty"`

	// Exit diagnostics. They record why and how an exit fired so a detection
	// failure can be told apart from a persistence or UI failure.
	//
	// ExitDetectedZone is the oscillator zone that armed the exit extreme.
	// ExitThreshold is the oscillator boundary the detection compared against
	// (always the outer extreme, independent of entry sensitivity).
	ExitDetectedZone string   `json:"exitDetectedZone,omitempty"`
	ExitThreshold    *float64 `json:"exitThreshold,omitempty"`
	// ExitObservedOscillator / ExitObservedPrice are the values the rule saw.
	ExitObservedOscillator *float64 `json:"exitObservedOscillator,omitempty"`
	ExitObservedPrice      *float64 `json:"exitObservedPrice,omitempty"`
	// ExitTrigger is "intrabar" for a live price event and "candle_close" for a
	// confirmed candle.
	ExitTrigger string `json:"exitTrigger,omitempty"`
	// ExitCalculationMode records the mode the exit was evaluated under.
	ExitCalculationMode string `json:"exitCalculationMode,omitempty"`
	// ExitEventTime is the market-data event time of the triggering event.
	ExitEventTime *time.Time `json:"exitEventTime,omitempty"`
	// ExitEffectiveSensitivity is the sensitivity the exit actually used. It is
	// captured when the trade is created and is never retroactively changed.
	ExitEffectiveSensitivity string `json:"exitEffectiveSensitivity,omitempty"`

	InvalidationReason string   `json:"invalidationReason,omitempty"`
	LastPrice          *float64 `json:"lastPrice,omitempty"`
	UnrealizedPnL      float64  `json:"unrealizedPnl"`
	RealizedPnL        *float64 `json:"realizedPnl,omitempty"`
	PnLPct             *float64 `json:"pnlPct,omitempty"`
	Quantity           *float64 `json:"quantity,omitempty"`
	Margin             *float64 `json:"margin,omitempty"`
	Leverage           float64  `json:"leverage"`
	Fees               *float64 `json:"fees,omitempty"`
	Capital            float64  `json:"capital"`

	RSILength     int     `json:"rsiLength"`
	OpenSmoothing int     `json:"openSmoothing"`
	CTMALength    int     `json:"ctMaLength"`
	UpperBand     float64 `json:"upperBand"`
	UpperExtreme  float64 `json:"upperExtreme"`
	LowerBand     float64 `json:"lowerBand"`
	LowerExtreme  float64 `json:"lowerExtreme"`

	ConfigSnapshot map[string]any `json:"configSnapshot,omitempty"`
	ConfigHash     string         `json:"configHash,omitempty"`
	Events         []SignalEvent  `json:"events,omitempty"`

	// SessionID is the application session that generated the signal.
	SessionID string `json:"sessionId,omitempty"`
	// GenerationMode is "forward" for signals generated after the session's
	// signal-generation boundary and "legacy" for pre-existing rows.
	GenerationMode string `json:"generationMode,omitempty"`
	// GeneratedAt is the UTC wall-clock moment the engine emitted the signal.
	GeneratedAt *time.Time `json:"generatedAt,omitempty"`
	// SourceEventTime is the market event (candle or live price) that triggered
	// the signal. It is never earlier than the session boundary for forward rows.
	SourceEventTime *time.Time `json:"sourceEventTime,omitempty"`

	// SetupID links the signal to the developing setup that produced it.
	SetupID *uuid.UUID `json:"setupId,omitempty"`
	// OpenedWhileActive records that this trade was opened while another trade
	// was still active. Setups are evaluated in parallel with open trades, so
	// this is a normal occurrence, recorded for auditability.
	OpenedWhileActive bool `json:"openedWhileActive,omitempty"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// SignalBoundary is the explicit, persisted start boundary for forward-only
// signal generation in one application session. Nothing is evaluated before it
// and no signal may carry an earlier source event time.
//
// Times are UTC. Zero values mean "not yet established".
//
// The trigger rules are:
//   - candle-close strategies only evaluate a confirmed candle whose close time
//     is at or after SignalStart (minus a small clock-skew allowance), so a
//     candle that was already complete during startup never qualifies;
//   - intrabar strategies (extreme exit sensitivity) only evaluate live price
//     events observed after SignalStart, never replayed ones.
//
// This type has no dependencies outside the standard library so the live engine
// and the API can share one definition of the boundary rule.
type SignalBoundary struct {
	SessionID string
	StartedAt time.Time
	ReadyAt   time.Time
	// SignalStart is the boundary itself: no signal source event may precede it.
	SignalStart time.Time
	// FirstEligibleCandleOpen is the open time of the first candle that is
	// allowed to drive a candle-close signal. It is derived from the boundary and
	// the timeframe so operators can see exactly which candle opens the session.
	FirstEligibleCandleOpen time.Time
	// Skew is the clock-skew allowance subtracted from the boundary.
	Skew time.Duration
	// Ready reports whether the engine has completed initialization.
	Ready bool
}

// NewSignalBoundary builds a boundary for one stream. readyAt is the UTC moment
// indicator initialization and market synchronization finished successfully.
func NewSignalBoundary(sessionID string, startedAt, readyAt time.Time, timeframe string, skew time.Duration) SignalBoundary {
	if skew < 0 {
		skew = 0
	}
	if readyAt.IsZero() {
		readyAt = startedAt
	}
	start := readyAt.Add(-skew).UTC()
	b := SignalBoundary{
		SessionID:   sessionID,
		StartedAt:   startedAt.UTC(),
		ReadyAt:     readyAt.UTC(),
		SignalStart: start,
		Skew:        skew,
		Ready:       true,
	}
	if d, err := TimeframeDuration(timeframe); err == nil && d > 0 {
		b.FirstEligibleCandleOpen = CandleOpenAt(start, d)
	}
	return b
}

// CandleOpenAt returns the open time of the timeframe bucket containing t.
func CandleOpenAt(t time.Time, duration time.Duration) time.Time {
	t = t.UTC()
	if duration <= 0 {
		return t
	}
	ms := t.UnixMilli()
	d := duration.Milliseconds()
	start := ms - mod(ms, d)
	return time.UnixMilli(start).UTC()
}

func mod(a, b int64) int64 {
	if b == 0 {
		return 0
	}
	r := a % b
	if r < 0 {
		r += b
	}
	return r
}

// QualifiesCandle reports whether a confirmed candle may drive signal
// generation. A candle qualifies only when it closed at or after the boundary;
// candles that were already closed during startup never do.
func (b SignalBoundary) QualifiesCandle(c Candle) bool {
	if !b.Ready || b.SignalStart.IsZero() {
		return false
	}
	if !c.Closed {
		return false
	}
	closeTime := c.CloseTime
	if closeTime.IsZero() {
		// Adapters that omit CloseTime: derive it from the open time so the rule
		// stays defined rather than silently accepting the candle.
		if d, err := TimeframeDuration(c.Timeframe); err == nil {
			closeTime = c.OpenTime.Add(d)
		}
	}
	if closeTime.IsZero() {
		return false
	}
	return !closeTime.Before(b.SignalStart)
}

// QualifiesLiveEvent reports whether a live price event observed at `at` may
// drive an intrabar rule. Events stamped before the boundary are replayed or
// stale and never qualify.
func (b SignalBoundary) QualifiesLiveEvent(at time.Time) bool {
	if !b.Ready || b.SignalStart.IsZero() {
		return false
	}
	if at.IsZero() {
		return false
	}
	return !at.Before(b.SignalStart)
}

// SourceTime returns the market event time that should be recorded on a signal
// triggered by the supplied candle.
func (b SignalBoundary) SourceTime(c Candle) time.Time {
	if !c.CloseTime.IsZero() {
		return c.CloseTime.UTC()
	}
	return c.OpenTime.UTC()
}

func (s *Signal) IsOpen() bool {
	switch s.Status {
	case StatusExtremeDetected, StatusWaitingReversal, StatusWaitingConfirmation, StatusConfirmed, StatusActive:
		return true
	}
	return false
}

type SignalEvent struct {
	ID              int64          `json:"id,omitempty"`
	SignalID        uuid.UUID      `json:"signalId"`
	EventType       string         `json:"eventType"`
	FromState       string         `json:"fromState,omitempty"`
	ToState         string         `json:"toState,omitempty"`
	CandleTime      time.Time      `json:"candleTime"`
	Price           *float64       `json:"price,omitempty"`
	OscillatorValue *float64       `json:"oscillatorValue,omitempty"`
	Message         string         `json:"message,omitempty"`
	Payload         map[string]any `json:"payload,omitempty"`
	CreatedAt       time.Time      `json:"createdAt"`
}

type BacktestSummary struct {
	InitialCapital   float64 `json:"initialCapital"`
	FinalCapital     float64 `json:"finalCapital"`
	CapitalMode      string  `json:"capitalMode"`
	TotalPnL         float64 `json:"totalPnl"`
	TotalReturnPct   float64 `json:"totalReturnPct"`
	TotalTrades      int     `json:"totalTrades"`
	Wins             int     `json:"wins"`
	Losses           int     `json:"losses"`
	Breakeven        int     `json:"breakeven"`
	WinRate          float64 `json:"winRate"`
	GrossProfit      float64 `json:"grossProfit"`
	GrossLoss        float64 `json:"grossLoss"`
	TotalFees        float64 `json:"totalFees"`
	MaxDrawdownPct   float64 `json:"maxDrawdownPct"`
	AveragePnL       float64 `json:"averagePnl"`
	AverageWin       float64 `json:"averageWin"`
	AverageLoss      float64 `json:"averageLoss"`
	LiquidatedTrades int     `json:"liquidatedTrades"`
	TerminatedEarly  bool    `json:"terminatedEarly"`

	// CalculationMode records which mode produced the run. Fidelity says whether
	// that mode could be reproduced faithfully from the available data: a
	// real-time run over closed OHLCV candles is explicitly reported as
	// approximate instead of being presented as a real-time simulation.
	CalculationMode string `json:"calculationMode"`
	Fidelity        string `json:"fidelity"`
	FidelityNote    string `json:"fidelityNote,omitempty"`

	// Parity diagnostics: the live path and the backtester must produce the same
	// indicator values from the same candles. These record what the backtester
	// actually calculated so the two can be compared numerically.
	WarmupBarsUsed    int     `json:"warmupBarsUsed"`
	FirstHARSIOpen    float64 `json:"firstHarsiOpen"`
	FirstHARSIClose   float64 `json:"firstHarsiClose"`
	LastHARSIOpen     float64 `json:"lastHarsiOpen"`
	LastHARSIClose    float64 `json:"lastHarsiClose"`
	LastHARSIColor    string  `json:"lastHarsiColor"`
	LastPriceEMA      float64 `json:"lastPriceEma"`
	LastPricePosition string  `json:"lastPricePosition"`
	LastClosePrice    float64 `json:"lastClosePrice"`
}

// Backtest fidelity values.
const (
	// BacktestFidelityExact means the run reproduced its calculation mode with
	// the data available.
	BacktestFidelityExact = "exact"
	// BacktestFidelityApproximate means the mode needed data the backtester
	// does not have (intrabar ticks) and was evaluated on closed candles.
	BacktestFidelityApproximate = "approximate"
	// BacktestFidelitySimulated means the mode was reproduced by replaying each
	// candle as an intrabar price path and recalculating the provisional
	// indicators at every step. It matches the live rule sequence, and differs
	// from a live session only where the true tick order inside a candle matters.
	BacktestFidelitySimulated = "simulated"
)

type Backtest struct {
	ID               uuid.UUID        `json:"id"`
	Status           string           `json:"status"`
	Progress         int              `json:"progress"`
	Exchange         string           `json:"exchange"`
	Symbol           string           `json:"symbol"`
	Timeframe        string           `json:"timeframe"`
	EntrySensitivity string           `json:"entrySensitivity"`
	ExitSensitivity  string           `json:"exitSensitivity"`
	CapitalMode      string           `json:"capitalMode"`
	StartTime        time.Time        `json:"startTime"`
	EndTime          time.Time        `json:"endTime"`
	Timezone         string           `json:"timezone"`
	InitialCapital   float64          `json:"initialCapital"`
	Leverage         float64          `json:"leverage"`
	FeeRate          float64          `json:"feeRate"`
	RSILength        int              `json:"rsiLength"`
	OpenSmoothing    int              `json:"openSmoothing"`
	CTMALength       int              `json:"ctMaLength"`
	ConfigSnapshot   map[string]any   `json:"configSnapshot,omitempty"`
	Summary          *BacktestSummary `json:"summary,omitempty"`
	Error            string           `json:"error,omitempty"`
	CandlesProcessed int              `json:"candlesProcessed"`
	CreatedAt        time.Time        `json:"createdAt"`
	StartedAt        *time.Time       `json:"startedAt,omitempty"`
	CompletedAt      *time.Time       `json:"completedAt,omitempty"`
}

type BacktestTrade struct {
	ID              int64          `json:"id"`
	BacktestID      uuid.UUID      `json:"backtestId"`
	Seq             int            `json:"seq"`
	Direction       Direction      `json:"direction"`
	EntryPrice      float64        `json:"entryPrice"`
	ExitPrice       float64        `json:"exitPrice"`
	EntryTime       time.Time      `json:"entryTime"`
	ExitTime        time.Time      `json:"exitTime"`
	EntryCandle     map[string]any `json:"entryCandle,omitempty"`
	ExitCandle      map[string]any `json:"exitCandle,omitempty"`
	Quantity        float64        `json:"quantity"`
	Margin          float64        `json:"margin"`
	Notional        float64        `json:"notional"`
	Leverage        float64        `json:"leverage"`
	Fees            float64        `json:"fees"`
	GrossPnL        float64        `json:"grossPnl"`
	NetPnL          float64        `json:"netPnl"`
	PnLPct          float64        `json:"pnlPct"`
	InitialCapital  float64        `json:"initialCapital"`
	FinalCapital    float64        `json:"finalCapital"`
	ExitReason      string         `json:"exitReason"`
	ExitSensitivity string         `json:"exitSensitivity"`
	Liquidated      bool           `json:"liquidated"`
	CreatedAt       time.Time      `json:"createdAt"`
}

// SignalSummary aggregates the same dataset as the signal history table, after
// applying the active filters. Incomplete (open) trades are counted as signals
// but are deliberately excluded from completed-trade metrics.
type SignalSummary struct {
	TotalSignals       int     `json:"totalSignals"`
	ConfirmedEntries   int     `json:"confirmedEntries"`
	Completed          int     `json:"completed"`
	Open               int     `json:"open"`
	Wins               int     `json:"wins"`
	Losses             int     `json:"losses"`
	Breakeven          int     `json:"breakeven"`
	WinRate            float64 `json:"winRate"`
	TotalRealizedPnL   float64 `json:"totalRealizedPnl"`
	AverageRealizedPnL float64 `json:"averageRealizedPnl"`
	AverageWin         float64 `json:"averageWin"`
	AverageLoss        float64 `json:"averageLoss"`
	AverageDurationSec float64 `json:"averageDurationSec"`
	LongSignals        int     `json:"longSignals"`
	ShortSignals       int     `json:"shortSignals"`
	Liquidated         int     `json:"liquidated"`
	TotalFees          float64 `json:"totalFees"`
}

func CandleToMap(c *Candle) map[string]any {
	if c == nil {
		return nil
	}
	b, _ := json.Marshal(c)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}
