// Package algorithm implements the deterministic, closed-candle state machine
// described in docs/ALGORITHM.md. It intentionally has no knowledge of
// exchanges, storage, or the frontend.
package algorithm

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/signal-platform/backend/internal/domain"
)

type Input struct {
	Candle domain.Candle
	Ready  bool

	HARSIOpen  float64
	HARSIClose float64
	HARSIRSI   float64
	HARSIColor string
	CTColor    string
	PriceEMA   float64
	EMAReady   bool
}

type Engine struct {
	cfg       domain.AlgoConfig
	exchange  string
	symbol    string
	timeframe string

	state   domain.SignalState
	current *domain.Signal
	signals []*domain.Signal

	prevOsc      float64
	hasPrevOsc   bool
	prevColor    string
	prevClose    float64
	hasPrevClose bool
}

func New(cfg domain.AlgoConfig, exchange, symbol, timeframe string) *Engine {
	return &Engine{
		cfg:       cfg,
		exchange:  exchange,
		symbol:    symbol,
		timeframe: timeframe,
		state:     domain.StateIdle,
	}
}

// Seed initializes the previous-candle context after indicator warm-up. The
// state machine itself always starts at IDLE for a live window or a backtest
// range; warm-up data is only used to make the first processed candle's
// crossings well-defined.
func (e *Engine) Seed(osc float64, color string, close float64) {
	e.prevOsc = osc
	e.hasPrevOsc = true
	e.prevColor = color
	e.prevClose = close
	e.hasPrevClose = true
}

func (e *Engine) Process(in Input) {
	if !in.Ready {
		return
	}
	switch e.state {
	case domain.StateIdle:
		e.processIdle(in)
	case domain.StateExtremeDetected:
		e.processExtreme(in)
	case domain.StateWaitingEntryConfirmation, domain.StateReversalDetected:
		e.processWaitingEntry(in)
	case domain.StateWaitingExitExtreme, domain.StateEntryConfirmed, domain.StateExitReversalDetected:
		e.processWaitingExit(in)
	}
	e.prevOsc = in.HARSIClose
	e.hasPrevOsc = true
	e.prevColor = in.HARSIColor
	e.prevClose = in.Candle.Close
	e.hasPrevClose = true
}

func (e *Engine) State() domain.SignalState { return e.state }
func (e *Engine) Current() *domain.Signal   { return e.current }
func (e *Engine) Signals() []*domain.Signal { return e.signals }

// Prune drops finished signals older than the cutoff from the in-memory list.
// Persisted history is never removed from the database.
func (e *Engine) Prune(before time.Time) {
	if len(e.signals) == 0 {
		return
	}
	kept := e.signals[:0]
	for _, s := range e.signals {
		if s == e.current || !s.ExtremeTime.Before(before) {
			kept = append(kept, s)
		}
	}
	e.signals = kept
}

func (e *Engine) processIdle(in Input) {
	sig := e.detectSetup(in)
	if sig == nil {
		return
	}
	e.current = sig
	e.state = domain.StateExtremeDetected
	// A colour reversal can already be present on the detection candle. The
	// specification allows the reversal candle and entry-confirmation candle to
	// be the same candle.
	e.processExtreme(in)
}

func (e *Engine) detectSetup(in Input) *domain.Signal {
	if !e.hasPrevOsc {
		return nil
	}
	zone := ""
	direction := domain.Long
	if e.crossedPositive(in.HARSIClose) {
		zone = string(domain.ZonePositive)
		direction = domain.Short
	} else if e.crossedNegative(in.HARSIClose) {
		zone = string(domain.ZoneNegative)
		direction = domain.Long
	} else {
		return nil
	}

	candle := in.Candle
	now := time.Now().UTC()
	sig := &domain.Signal{
		Exchange:         e.exchange,
		Symbol:           e.symbol,
		Timeframe:        e.timeframe,
		EntrySensitivity: e.cfg.EntrySensitivity,
		ExitSensitivity:  e.cfg.ExitSensitivity,
		Direction:        direction,
		Status:           domain.StatusExtremeDetected,
		State:            domain.StateExtremeDetected,
		ExtremeZone:      domain.Zone(zone),
		ExtremeValue:     in.HARSIClose,
		ExtremeTime:      candle.OpenTime.UTC(),
		ExtremeCandle:    &candle,
		Leverage:         e.cfg.Leverage,
		Capital:          e.cfg.Capital,
		RSILength:        e.cfg.RSILength,
		OpenSmoothing:    e.cfg.OpenSmoothing,
		CTMALength:       e.cfg.CTMALength,
		UpperBand:        e.cfg.UpperBand,
		UpperExtreme:     e.cfg.UpperExtreme,
		LowerBand:        e.cfg.LowerBand,
		LowerExtreme:     e.cfg.LowerExtreme,
		ConfigHash:       ConfigFingerprint(e.cfg),
		ConfigSnapshot: map[string]any{
			"entrySensitivity": e.cfg.EntrySensitivity,
			"exitSensitivity":  e.cfg.ExitSensitivity,
			"rsiLength":        e.cfg.RSILength,
			"openSmoothing":    e.cfg.OpenSmoothing,
			"ctMaLength":       e.cfg.CTMALength,
			"upperBand":        e.cfg.UpperBand,
			"upperExtreme":     e.cfg.UpperExtreme,
			"lowerBand":        e.cfg.LowerBand,
			"lowerExtreme":     e.cfg.LowerExtreme,
			"capital":          e.cfg.Capital,
			"leverage":         e.cfg.Leverage,
			"feeRate":          e.cfg.FeeRate,
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
	e.signals = append(e.signals, sig)
	e.emit(sig, "EXTREME_DETECTED", domain.StateIdle, domain.StateExtremeDetected, in, in.Candle.Close, in.HARSIClose,
		fmt.Sprintf("%s extreme detected at %.2f", strings.ToLower(zone), in.HARSIClose),
		map[string]any{"zone": zone, "oscillator": in.HARSIClose, "direction": direction})
	return sig
}

func (e *Engine) processExtreme(in Input) {
	sig := e.current
	if sig == nil {
		e.state = domain.StateIdle
		return
	}
	if e.oppositeExtremeReached(sig, in.HARSIClose) {
		e.invalidate(sig, in, "OPPOSITE_EXTREME_BEFORE_CONFIRMATION",
			"oscillator entered the opposite extreme zone before entry confirmation")
		e.processIdle(in)
		return
	}
	if !e.isReversal(sig, in.HARSIColor) {
		return
	}

	reversalTime := in.Candle.OpenTime.UTC()
	reversalValue := in.HARSIClose
	reversalCandle := in.Candle
	sig.ReversalTime = &reversalTime
	sig.ReversalValue = &reversalValue
	sig.ReversalCandle = &reversalCandle
	e.emit(sig, "REVERSAL_DETECTED", domain.StateExtremeDetected, domain.StateReversalDetected, in,
		in.Candle.Close, in.HARSIClose, "oscillator colour reversed", map[string]any{"color": in.HARSIColor})
	e.emit(sig, "WAITING_ENTRY_CONFIRMATION", domain.StateReversalDetected, domain.StateWaitingEntryConfirmation, in,
		in.Candle.Close, in.HARSIClose, "waiting for CT Volume / EMA confirmation", nil)

	e.state = domain.StateWaitingEntryConfirmation
	if e.entryConfirmed(sig, in) {
		e.confirmEntry(sig, in)
	}
}

func (e *Engine) processWaitingEntry(in Input) {
	sig := e.current
	if sig == nil {
		e.state = domain.StateIdle
		return
	}
	if e.oppositeExtremeReached(sig, in.HARSIClose) {
		e.invalidate(sig, in, "OPPOSITE_EXTREME_BEFORE_CONFIRMATION",
			"oscillator entered the opposite extreme zone before entry confirmation")
		e.processIdle(in)
		return
	}
	if e.entryConfirmed(sig, in) {
		e.confirmEntry(sig, in)
	}
}

func (e *Engine) confirmEntry(sig *domain.Signal, in Input) {
	entryPrice := in.Candle.Close
	entryTime := in.Candle.OpenTime.UTC()
	entryCandle := in.Candle
	sig.EntryTime = &entryTime
	sig.EntryPrice = &entryPrice
	sig.EntryCandle = &entryCandle

	margin := e.cfg.Capital
	if margin < 0 {
		margin = 0
	}
	notional := margin * e.cfg.Leverage
	quantity := 0.0
	if entryPrice > 0 {
		quantity = notional / entryPrice
	}
	entryFee := notional * e.cfg.FeeRate
	sig.Margin = &margin
	sig.Quantity = &quantity
	sig.Fees = &entryFee
	sig.LastPrice = &entryPrice
	sig.UnrealizedPnL = 0

	e.emit(sig, "ENTRY_CONFIRMED", domain.StateWaitingEntryConfirmation, domain.StateEntryConfirmed, in,
		entryPrice, in.HARSIClose, fmt.Sprintf("%s entry confirmed at EMA", sig.Direction),
		map[string]any{"entryPrice": entryPrice, "quantity": quantity, "margin": margin, "leverage": e.cfg.Leverage})
	e.emit(sig, "EXIT_MONITORING", domain.StateEntryConfirmed, domain.StateWaitingExitExtreme, in,
		entryPrice, in.HARSIClose, "trade active; waiting for opposite extreme and exit reversal", nil)

	e.state = domain.StateWaitingExitExtreme
}

func (e *Engine) processWaitingExit(in Input) {
	sig := e.current
	if sig == nil {
		e.state = domain.StateIdle
		return
	}

	// Extreme exit sensitivity: complete on the very first opposite-extreme
	// touch. On confirmed candles this is the candle whose oscillator touches
	// the extreme; the live manager additionally triggers the same rule on the
	// provisional intrabar oscillator before the candle closes.
	if e.cfg.ExitSensitivity == domain.ExitSensitivityExtreme {
		if sig.ExitExtremeTime == nil && e.exitExtremeReached(sig, in.HARSIClose) {
			t := in.Candle.OpenTime.UTC()
			v := in.HARSIClose
			sig.ExitExtremeTime = &t
			sig.ExitExtremeValue = &v
			e.emit(sig, "EXIT_EXTREME_DETECTED", domain.StateWaitingExitExtreme, domain.StateWaitingExitExtreme, in,
				in.Candle.Close, in.HARSIClose, "opposite extreme reached; extreme exit sensitivity closes immediately", nil)
			e.closeTrade(sig, in, in.Candle.Close, t, &in.Candle, "EXIT_EXTREME",
				domain.StateWaitingExitExtreme, in.Candle.OpenTime.UTC())
		}
		return
	}

	// Regular exit sensitivity: wait for the opposite extreme, then wait for the
	// first reverted-colour candle sequence to close.
	if sig.ExitExtremeTime == nil {
		if e.exitExtremeReached(sig, in.HARSIClose) {
			t := in.Candle.OpenTime.UTC()
			v := in.HARSIClose
			sig.ExitExtremeTime = &t
			sig.ExitExtremeValue = &v
			e.emit(sig, "EXIT_EXTREME_DETECTED", domain.StateWaitingExitExtreme, domain.StateWaitingExitExtreme, in,
				in.Candle.Close, in.HARSIClose, "opposite extreme reached; waiting for exit reversal candle", nil)
		}
		return
	}

	exitColor := "red"
	if sig.Direction == domain.Long {
		exitColor = "green"
	}
	if in.HARSIColor != exitColor {
		return
	}

	exitTime := in.Candle.OpenTime.UTC()
	exitCandle := in.Candle
	sig.ExitReversalTime = &exitTime
	e.emit(sig, "EXIT_REVERSAL_DETECTED", domain.StateWaitingExitExtreme, domain.StateExitReversalDetected, in,
		in.Candle.Close, in.HARSIClose, "exit reversal candle closed", map[string]any{"color": in.HARSIColor})

	e.closeTrade(sig, in, in.Candle.Close, exitTime, &exitCandle, "EXIT_REVERSAL",
		domain.StateExitReversalDetected, exitTime)
}

// ExitAtPrice completes the currently active trade at the supplied price. It is
// used by the live manager for intrabar extreme exits. The method is idempotent:
// repeated calls after the first successful exit are ignored, which guarantees
// exactly-once trade closure across duplicate/out-of-order market events.
func (e *Engine) ExitAtPrice(in Input, price float64, at time.Time, reason string) bool {
	sig := e.current
	if sig == nil || sig.ExitTime != nil || sig.EntryPrice == nil || price <= 0 {
		return false
	}
	switch e.state {
	case domain.StateWaitingExitExtreme, domain.StateEntryConfirmed, domain.StateExitReversalDetected:
	default:
		return false
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	sig.ExitExtremeTime = timePtr(at)
	sig.ExitExtremeValue = floatPtr(in.HARSIClose)
	if sig.ExitReason == "" {
		sig.ExitReason = reason
	}
	e.emit(sig, "EXIT_EXTREME_DETECTED", e.state, domain.StateWaitingExitExtreme,
		in, price, in.HARSIClose, "opposite extreme reached on real-time price; closing trade immediately",
		map[string]any{"reason": reason, "source": "realtime"})
	exitCandle := in.Candle
	e.closeTrade(sig, in, price, at, &exitCandle, reason, domain.StateWaitingExitExtreme, at)
	return true
}

// ExitExtremeReached reports whether the supplied oscillator value has reached
// the opposite exit extreme for the active trade.
func (e *Engine) ExitExtremeReached(sig *domain.Signal, oscillator float64) bool {
	return e.exitExtremeReached(sig, oscillator)
}

func (e *Engine) closeTrade(sig *domain.Signal, in Input, exitPrice float64, exitTime time.Time,
	exitCandle *domain.Candle, reason string, from domain.SignalState, eventTime time.Time) {
	if exitTime.IsZero() {
		exitTime = time.Now().UTC()
	}
	if eventTime.IsZero() {
		eventTime = exitTime
	}
	entryPrice := 0.0
	if sig.EntryPrice != nil {
		entryPrice = *sig.EntryPrice
	}
	quantity := 0.0
	if sig.Quantity != nil {
		quantity = *sig.Quantity
	}
	gross := sig.Direction.Sign() * (exitPrice - entryPrice) * quantity
	entryNotional := entryPrice * quantity
	exitNotional := exitPrice * quantity
	fees := (entryNotional + exitNotional) * e.cfg.FeeRate
	net := gross - fees
	capital := sig.Capital
	if capital <= 0 {
		capital = e.cfg.Capital
	}
	if capital > 0 && net < -capital {
		net = -capital
	}
	finalCapital := capital + net
	if finalCapital < 0 {
		finalCapital = 0
	}
	pnlPct := 0.0
	if capital > 0 {
		pnlPct = net / capital * 100
	}
	sig.ExitTime = timePtr(exitTime)
	sig.ExitPrice = floatPtr(exitPrice)
	sig.ExitCandle = exitCandle
	sig.ExitReason = reason
	sig.RealizedPnL = floatPtr(net)
	sig.PnLPct = floatPtr(pnlPct)
	sig.Fees = floatPtr(fees)
	sig.LastPrice = floatPtr(exitPrice)
	sig.UnrealizedPnL = 0

	e.emitAt(sig, "COMPLETED", from, domain.StateCompleted, eventTime,
		exitPrice, in.HARSIClose, "trade completed",
		map[string]any{
			"entryPrice": entryPrice, "exitPrice": exitPrice, "grossPnl": gross, "netPnl": net,
			"fees": fees, "finalCapital": finalCapital, "pnlPct": pnlPct, "exitReason": reason,
			"exitSensitivity": e.cfg.ExitSensitivity,
		})

	e.state = domain.StateIdle
	e.current = nil
}

func timePtr(t time.Time) *time.Time { return &t }
func floatPtr(v float64) *float64    { return &v }

func (e *Engine) invalidate(sig *domain.Signal, in Input, reason, message string) {
	sig.InvalidationReason = reason
	e.emit(sig, "INVALIDATED", sig.State, domain.StateInvalidated, in, in.Candle.Close, in.HARSIClose, message,
		map[string]any{"reason": reason})
	e.state = domain.StateIdle
	e.current = nil
}

func (e *Engine) crossedPositive(curr float64) bool {
	if !e.hasPrevOsc {
		return false
	}
	if e.cfg.EntrySensitivity == domain.EntrySensitivityHigh {
		return e.prevOsc <= e.cfg.UpperExtreme && curr > e.cfg.UpperExtreme
	}
	return e.prevOsc < e.cfg.UpperBand && curr >= e.cfg.UpperBand && curr <= e.cfg.UpperExtreme
}

func (e *Engine) crossedNegative(curr float64) bool {
	if !e.hasPrevOsc {
		return false
	}
	if e.cfg.EntrySensitivity == domain.EntrySensitivityHigh {
		return e.prevOsc >= e.cfg.LowerExtreme && curr < e.cfg.LowerExtreme
	}
	return e.prevOsc > e.cfg.LowerBand && curr <= e.cfg.LowerBand && curr >= e.cfg.LowerExtreme
}

func (e *Engine) oppositeExtremeReached(sig *domain.Signal, curr float64) bool {
	if !e.hasPrevOsc {
		return false
	}
	if sig.Direction == domain.Short {
		return e.crossedNegative(curr)
	}
	return e.crossedPositive(curr)
}

func (e *Engine) exitExtremeReached(sig *domain.Signal, curr float64) bool {
	// Exit extremes always use the outer threshold, independent of sensitivity.
	if sig.Direction == domain.Short {
		return curr <= e.cfg.LowerExtreme
	}
	return curr >= e.cfg.UpperExtreme
}

func (e *Engine) isReversal(sig *domain.Signal, color string) bool {
	if e.prevColor == "" {
		return false
	}
	if sig.Direction == domain.Short {
		return color == "red" && e.prevColor == "green"
	}
	return color == "green" && e.prevColor == "red"
}

func (e *Engine) entryConfirmed(sig *domain.Signal, in Input) bool {
	if !in.EMAReady || in.PriceEMA <= 0 {
		return false
	}
	if sig.Direction == domain.Short {
		return in.CTColor == "red" && in.Candle.Close < in.PriceEMA
	}
	return in.CTColor == "green" && in.Candle.Close > in.PriceEMA
}

// ConfigFingerprint isolates persisted live signals produced by different
// algorithm configurations. Changing settings never rewrites old signal rows.
func ConfigFingerprint(cfg domain.AlgoConfig) string {
	raw := fmt.Sprintf("%s|%s|%d|%d|%d|%s|%.4f|%.4f|%.4f|%.4f|%.4f|%.4f|%.4f",
		cfg.EntrySensitivity, cfg.ExitSensitivity, cfg.RSILength, cfg.OpenSmoothing, cfg.CTMALength, cfg.CTMAType,
		cfg.UpperBand, cfg.UpperExtreme, cfg.LowerBand, cfg.LowerExtreme, cfg.Capital, cfg.Leverage, cfg.FeeRate)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:8])
}

func (e *Engine) emit(sig *domain.Signal, eventType string, from, to domain.SignalState, in Input,
	price, oscillator float64, message string, payload map[string]any) {
	e.emitAt(sig, eventType, from, to, in.Candle.OpenTime.UTC(), price, oscillator, message, payload)
}

func (e *Engine) emitAt(sig *domain.Signal, eventType string, from, to domain.SignalState, candleTime time.Time,
	price, oscillator float64, message string, payload map[string]any) {
	sig.State = to
	sig.Status = statusForState(to)
	sig.UpdatedAt = time.Now().UTC()
	priceCopy := price
	oscCopy := oscillator
	event := domain.SignalEvent{
		EventType:       eventType,
		FromState:       string(from),
		ToState:         string(to),
		CandleTime:      candleTime,
		Price:           &priceCopy,
		OscillatorValue: &oscCopy,
		Message:         message,
		Payload:         payload,
		CreatedAt:       time.Now().UTC(),
	}
	sig.Events = append(sig.Events, event)
}

func statusForState(state domain.SignalState) domain.SignalStatus {
	switch state {
	case domain.StateExtremeDetected:
		return domain.StatusExtremeDetected
	case domain.StateReversalDetected, domain.StateWaitingEntryConfirmation:
		return domain.StatusWaitingConfirmation
	case domain.StateEntryConfirmed:
		return domain.StatusConfirmed
	case domain.StateWaitingExitExtreme, domain.StateExitReversalDetected:
		return domain.StatusActive
	case domain.StateCompleted:
		return domain.StatusCompleted
	case domain.StateInvalidated:
		return domain.StatusInvalidated
	default:
		return domain.StatusExtremeDetected
	}
}
