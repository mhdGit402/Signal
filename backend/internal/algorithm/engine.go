// Package algorithm implements the deterministic, closed-candle state machine
// described in docs/ALGORITHM.md. It intentionally has no knowledge of
// exchanges, storage, or the frontend.
package algorithm

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/signal-platform/backend/internal/domain"
	"github.com/signal-platform/backend/internal/indicators"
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

	// state is the ACTIVE TRADE lifecycle state. It is independent of the
	// setups below: an open trade never blocks a new opposite-direction setup.
	state   domain.SignalState
	current *domain.Signal
	signals []*domain.Signal

	// setups are developing signals tracked in parallel with the active trade.
	// Each one walks its own state machine; confirming one creates a signal
	// without touching the trade that is already open.
	setups      []*domain.Setup
	setupByID   map[uuid.UUID]*domain.Setup
	setupColors map[uuid.UUID]string

	prevOsc      float64
	hasPrevOsc   bool
	prevColor    string
	realtime     bool
	prevClose    float64
	hasPrevClose bool

	// boundary is the forward-only signal-generation boundary. A zero boundary
	// means "ungated": every Process/ExitAtPrice call is evaluated. The live
	// engine always sets an explicit boundary before the first event; the
	// backtester deliberately leaves it unset because it replays a bounded range.
	boundary    domain.SignalBoundary
	boundarySet bool
}

func New(cfg domain.AlgoConfig, exchange, symbol, timeframe string) *Engine {
	return &Engine{
		cfg:         cfg,
		exchange:    exchange,
		symbol:      symbol,
		timeframe:   timeframe,
		state:       domain.StateIdle,
		setupByID:   map[uuid.UUID]*domain.Setup{},
		setupColors: map[uuid.UUID]string{},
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

// SetSignalBoundary installs the forward-only signal-generation boundary. Once
// set, the engine refuses to open a new setup from any candle or live event
// that precedes it, so historical warm-up data can never produce signals.
func (e *Engine) SetSignalBoundary(b domain.SignalBoundary) {
	e.boundary = b
	e.boundarySet = true
}

// SignalBoundary returns the installed boundary and whether one is set.
func (e *Engine) SignalBoundary() (domain.SignalBoundary, bool) { return e.boundary, e.boundarySet }

// SignalStart reports the installed boundary time, or the zero time when the
// engine is ungated.
func (e *Engine) SignalStart() time.Time {
	if !e.boundarySet {
		return time.Time{}
	}
	return e.boundary.SignalStart
}

// Process evaluates one market-data event.
//
// Two independent lifecycles run here on the same event:
//
//  1. the active trade, which only consumes its own exit rules;
//  2. every developing setup, which walks the entry sequence regardless of
//     whether a trade is open.
//
// Neither can block the other. A trade completing and a setup confirming may
// happen on the same event.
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

	// Setups are evaluated after the trade so a trade that just completed frees
	// its direction, but never instead of the trade: both run on every event.
	// A qualifying crossing opens a setup for the direction the trade is not
	// using; every developing setup then advances on the same event, so several
	// conditions satisfied by one candle are all consumed by it.
	e.maybeCreateSetups(in, e.boundaryMode())
	e.advanceSetups(in)
	// A setup that reached ENTRY_CONFIRMED on this event becomes a normal signal
	// immediately, whether or not another trade is still open.
	e.confirmReadySetups(in)

	e.prevOsc = in.HARSIClose
	e.hasPrevOsc = true
	e.prevColor = in.HARSIColor
	e.prevClose = in.Candle.Close
	e.hasPrevClose = true
}

func (e *Engine) State() domain.SignalState { return e.state }
func (e *Engine) Current() *domain.Signal   { return e.current }
func (e *Engine) Signals() []*domain.Signal { return e.signals }

// Restore re-attaches a trade that was persisted by a previous process run so
// recovery can continue monitoring it. The signal is adopted as the current
// trade, in memory only: nothing is re-generated and no new record is created.
// It is used by the live manager during startup recovery.
//
// Restore returns false when the signal cannot be resumed (no open status, or
// its lifecycle already ended), in which case the engine is left untouched.
func (e *Engine) Restore(sig domain.Signal) bool {
	if sig.ID == uuid.Nil || sig.ExitTime != nil {
		return false
	}
	switch sig.Status {
	case domain.StatusExtremeDetected, domain.StatusWaitingReversal,
		domain.StatusWaitingConfirmation, domain.StatusConfirmed, domain.StatusActive:
	default:
		return false
	}
	restored := sig
	restored.Events = nil
	state := restored.State
	switch restored.Status {
	case domain.StatusExtremeDetected:
		state = domain.StateExtremeDetected
	case domain.StatusWaitingReversal:
		state = domain.StateReversalDetected
	case domain.StatusWaitingConfirmation:
		state = domain.StateWaitingEntryConfirmation
	case domain.StatusConfirmed:
		state = domain.StateEntryConfirmed
	case domain.StatusActive:
		state = domain.StateWaitingExitExtreme
	}
	restored.State = state
	restored.UpdatedAt = time.Now().UTC()

	// Provenance is immutable: a recovered trade keeps the session and event
	// time it was created with, so a restart can never present an earlier
	// signal as one generated by the new session. The store also refuses to
	// overwrite these columns, so both layers agree.
	if restored.GenerationMode == "" {
		restored.GenerationMode = domain.GenerationModeForward
	}

	e.current = &restored
	e.state = state
	e.signals = append(e.signals, e.current)

	// The previous-candle context (prevOsc / prevColor / prevClose) is NOT
	// taken from the restored trade. It belongs to the market data, not to the
	// trade: the live manager seeds it from the warm-up before restoring, and
	// overwriting it here with the trade's own extreme value would corrupt the
	// crossing detection the exit rule depends on.
	return true
}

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
	if !e.entryEligible(in) {
		return
	}
	// With no trade open every qualifying direction may form a setup.
	e.maybeCreateSetups(in, e.boundaryMode())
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
	// Forward-only guard: a setup may never be opened from an event that
	// precedes the signal-generation boundary.
	if !e.entryEligible(in) {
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
		// The exit rule is captured now and never re-read from the live
		// configuration, so an open trade keeps the sensitivity it was created
		// with even if the global setting changes underneath it.
		ExitEffectiveSensitivity: e.cfg.ExitSensitivity,
		Direction:                direction,
		Status:                   domain.StatusExtremeDetected,
		State:                    domain.StateExtremeDetected,
		ExtremeZone:              domain.Zone(zone),
		ExtremeValue:             in.HARSIClose,
		ExtremeTime:              candle.OpenTime.UTC(),
		ExtremeCandle:            &candle,
		Leverage:                 e.cfg.Leverage,
		Capital:                  e.cfg.Capital,
		RSILength:                e.cfg.RSILength,
		OpenSmoothing:            e.cfg.OpenSmoothing,
		CTMALength:               e.cfg.CTMALength,
		UpperBand:                e.cfg.UpperBand,
		UpperExtreme:             e.cfg.UpperExtreme,
		LowerBand:                e.cfg.LowerBand,
		LowerExtreme:             e.cfg.LowerExtreme,
		ConfigHash:               ConfigFingerprint(e.cfg),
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
	if e.boundarySet {
		sig.SessionID = e.boundary.SessionID
		sig.GenerationMode = domain.GenerationModeForward
		generatedAt := now
		sig.GeneratedAt = &generatedAt
		sourceTime := e.boundary.SourceTime(candle)
		sig.SourceEventTime = &sourceTime
	}
	e.signals = append(e.signals, sig)
	e.emit(sig, "EXTREME_DETECTED", domain.StateIdle, domain.StateExtremeDetected, in, in.Candle.Close, in.HARSIClose,
		fmt.Sprintf("%s extreme detected at %.2f", strings.ToLower(zone), in.HARSIClose),
		map[string]any{"zone": zone, "oscillator": in.HARSIClose, "direction": direction})
	return sig
}

func (e *Engine) processExtreme(in Input) {
	e.maybeCreateSetups(in, e.boundaryMode())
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
	e.maybeCreateSetups(in, e.boundaryMode())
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
	//
	// The decision uses the sensitivity captured when the trade was created, not
	// the current global setting: changing the setting must never rewrite the
	// exit rule of a trade that is already open.
	if e.effectiveExitSensitivity(sig) == domain.ExitSensitivityExtreme {
		if sig.ExitExtremeTime == nil && e.exitExtremeReached(sig, in.HARSIClose) {
			t := in.Candle.OpenTime.UTC()
			v := in.HARSIClose
			sig.ExitExtremeTime = &t
			sig.ExitExtremeValue = &v
			e.recordExitDetection(sig, in, domain.ExitTriggerCandleClose, in.Candle.Close, v, t, e.boundaryMode())
			e.emit(sig, "EXIT_EXTREME_DETECTED", domain.StateWaitingExitExtreme, domain.StateWaitingExitExtreme, in,
				in.Candle.Close, in.HARSIClose, "opposite extreme reached; extreme exit sensitivity closes immediately", nil)
			e.closeTrade(sig, in, in.Candle.Close, t, &in.Candle, domain.ExitReasonOppositeExtremeTouched,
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
			e.recordExitDetection(sig, in, domain.ExitTriggerCandleClose, in.Candle.Close, v, t, e.boundaryMode())
			e.emit(sig, "EXIT_EXTREME_DETECTED", domain.StateWaitingExitExtreme, domain.StateWaitingExitExtreme, in,
				in.Candle.Close, in.HARSIClose, "opposite extreme reached; waiting for exit reversal candle", nil)
		}
		return
	}

	// The reversal candle must be the opposite colour to the signal direction.
	if sig.Direction == domain.Long {
		if !isBearish(in.HARSIColor) {
			return
		}
	} else if !isBullish(in.HARSIColor) {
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
//
// A live event stamped before the signal-generation boundary is never replayed
// into an exit.
func (e *Engine) ExitAtPrice(in Input, price float64, at time.Time, reason string) bool {
	sig := e.current
	if sig == nil || sig.ExitTime != nil || sig.EntryPrice == nil || price <= 0 {
		return false
	}
	// Forward-only: the intrabar rule only ever sees live events observed after
	// the boundary. A zero time means "now", which is always after it.
	if e.boundarySet && !at.IsZero() && !e.boundary.QualifiesLiveEvent(at) {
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
	e.recordExitDetection(sig, in, domain.ExitTriggerIntrabar, price, in.HARSIClose, at, e.boundaryMode())
	// Extreme sensitivity always reports the same reason, so a touch is
	// distinguishable from a candle-close exit in history and reports.
	if reason == "EXIT_EXTREME" {
		reason = domain.ExitReasonOppositeExtremeTouched
	}
	if sig.ExitReason == "" {
		sig.ExitReason = reason
	}
	e.emit(sig, "EXIT_EXTREME_DETECTED", e.state, domain.StateWaitingExitExtreme,
		in, price, in.HARSIClose, "opposite extreme reached on real-time price; closing trade immediately",
		map[string]any{"reason": reason, "source": "realtime", "observedOscillator": in.HARSIClose,
			"exitThreshold": e.exitThreshold(sig)})
	exitCandle := in.Candle
	e.closeTrade(sig, in, price, at, &exitCandle, reason, domain.StateWaitingExitExtreme, at)
	return true
}

// SimulateTick feeds one intrabar price observation of the forming candle to the
// engine. It is the backtest counterpart of a live tick: the extreme-exit rule is
// the only rule that may act on it, and the trade is closed at the observed price
// exactly as it is live.
func (e *Engine) SimulateTick(in Input, price float64) bool {
	if e.current == nil || e.current.Status != domain.StatusActive || price <= 0 {
		return false
	}
	if !in.Ready || !e.ExitExtremeReached(e.current, in.HARSIClose) {
		return false
	}
	return e.ExitAtPrice(in, price, in.Candle.OpenTime, "EXIT_EXTREME")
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

// entryEligible reports whether the supplied confirmed candle may open a new
// setup. With no boundary installed (backtest replay) every ready candle is
// eligible. With a boundary installed only candles that closed at or after it
// are eligible; warm-up candles that only initialized indicators never are.
func (e *Engine) entryEligible(in Input) bool {
	if !e.boundarySet {
		return true
	}
	return e.boundary.QualifiesCandle(in.Candle)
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

// effectiveExitSensitivity is the sensitivity a trade's exit actually uses.
//
// It is captured when the trade is created and never re-read from the live
// configuration, so changing the global setting cannot silently rewrite the
// rules of a trade that is already open. A trade restored from the database
// keeps the value it was created with.
func (e *Engine) effectiveExitSensitivity(sig *domain.Signal) string {
	if sig != nil && sig.ExitEffectiveSensitivity != "" {
		return sig.ExitEffectiveSensitivity
	}
	if sig != nil && sig.ExitSensitivity != "" {
		return sig.ExitSensitivity
	}
	return e.cfg.ExitSensitivity
}

// ExitExtremeReachedFor reports whether the oscillator has reached the exit
// extreme for this trade under the trade's own captured sensitivity.
func (e *Engine) ExitExtremeReachedFor(sig *domain.Signal, oscillator float64) bool {
	return e.exitExtremeReached(sig, oscillator)
}

func (e *Engine) exitExtremeReached(sig *domain.Signal, curr float64) bool {
	// A short trade exits at the lower extreme, a long trade at the upper one.
	if exitReached(sig.Direction, curr, e.exitThreshold(sig)) {
		return true
	}
	// Extreme exit sensitivity: the touch is an extreme reading, so it counts
	// whichever side of the oscillator it appears on. The outer opposite extreme
	// is the primary trigger; a reading past the extreme the setup came from also
	// means the move has run its course and the trade is over. Regular sensitivity
	// keeps the outer opposite extreme only.
	if e.effectiveExitSensitivity(sig) == domain.ExitSensitivityExtreme {
		return math.Abs(curr) >= e.exitThreshold(sig)
	}
	return false
}

// exitReached is the arithmetic of exitExtremeReached, extracted so it can be
// covered directly: the comparison alone decides the rule, and it must not
// depend on the caller.
func exitReached(direction domain.Direction, curr, threshold float64) bool {
	if direction == domain.Short {
		return curr <= threshold
	}
	return curr >= threshold
}

// exitThreshold is the oscillator boundary an active trade must reach to exit.
//
// It is always the OUTER extreme on the opposite side of the trade and is
// independent of the entry sensitivity, so a "high" entry sensitivity (which
// detects setups beyond the extreme) cannot make the exit unreachable.
func (e *Engine) exitThreshold(sig *domain.Signal) float64 {
	if sig.Direction == domain.Short {
		return e.cfg.LowerExtreme
	}
	return e.cfg.UpperExtreme
}

// EffectiveExitSensitivity reports the exit rule this trade is actually running
// under: the sensitivity captured when it was created, never the live setting.
func (e *Engine) EffectiveExitSensitivity(sig *domain.Signal) string {
	return e.effectiveExitSensitivity(sig)
}

// ExitThreshold reports the oscillator boundary the active trade must reach.
func (e *Engine) ExitThreshold(sig *domain.Signal) float64 { return e.exitThreshold(sig) }

// boundaryMode reports which calculation mode is in force for this engine.
// The engine itself is mode-agnostic: it is told by the live manager (real-time
// provisional evaluation) or runs on closed candles only (candle-close mode and
// backtests). It is recorded on the signal for diagnostics.
func (e *Engine) boundaryMode() string {
	if e.realtime {
		return domain.DataModeRealTime
	}
	return domain.DataModeCandleClose
}

// SetCalculationMode records which calculation mode evaluates this engine.
func (e *Engine) SetCalculationMode(mode string) {
	e.realtime = mode == domain.DataModeRealTime
}

// recordExitDetection stores exactly what the exit rule saw when it fired:
// the zone that armed the trade, the threshold it compared against, the
// observed oscillator and price, the trigger source and the event time.
func (e *Engine) recordExitDetection(sig *domain.Signal, in Input, trigger string,
	price, oscillator float64, at time.Time, mode string) {
	if sig == nil {
		return
	}
	if trigger != "" {
		sig.ExitTrigger = trigger
	}
	if mode != "" {
		sig.ExitCalculationMode = mode
	}
	if !at.IsZero() {
		t := at.UTC()
		sig.ExitEventTime = &t
	}
	// The detected zone is the oscillator side the trade actually exited on, not
	// the side the trade is on: an exit can be observed at either extreme.
	zone := domain.ZoneNegative
	if oscillator > 0 {
		zone = domain.ZonePositive
	}
	sig.ExitDetectedZone = string(zone)
	// The recorded threshold is the boundary of the zone the exit was observed on.
	threshold := e.exitThreshold(sig)
	if zone == domain.ZonePositive {
		threshold = e.cfg.UpperExtreme
	} else {
		threshold = e.cfg.LowerExtreme
	}
	sig.ExitThreshold = &threshold
	sig.ExitObservedOscillator = floatPtr(oscillator)
	sig.ExitObservedPrice = floatPtr(price)
	if sig.ExitEffectiveSensitivity == "" {
		sig.ExitEffectiveSensitivity = e.effectiveExitSensitivity(sig)
	}
}

// isBullish / isBearish apply the Pine source's candle classification to a
// HARSI colour. The source paints `C > O ? up : down`, so a doji is bearish and
// the platform's extra "neutral" colour must behave exactly like the bearish
// one here — the strategy must not gain a third state.
func isBullish(color string) bool { return color == indicators.ColorGreen }
func isBearish(color string) bool {
	return color == indicators.ColorRed || color == indicators.ColorNeutral
}

func (e *Engine) isReversal(sig *domain.Signal, color string) bool {
	if e.prevColor == "" {
		return false
	}
	if sig.Direction == domain.Short {
		return isBearish(color) && isBullish(e.prevColor)
	}
	return isBullish(color) && isBearish(e.prevColor)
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
	if e.boundarySet {
		// Provenance travels with the signal through every lifecycle update so a
		// persisted row can always be attributed to a session and an event.
		if sig.SessionID == "" {
			sig.SessionID = e.boundary.SessionID
		}
		if sig.GenerationMode == "" {
			sig.GenerationMode = domain.GenerationModeForward
		}
		if sig.GeneratedAt == nil {
			generatedAt := time.Now().UTC()
			sig.GeneratedAt = &generatedAt
		}
		if sig.SourceEventTime == nil && !candleTime.IsZero() {
			sourceTime := candleTime.UTC()
			sig.SourceEventTime = &sourceTime
		}
	}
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

// LowerExtremeForTest exposes the configured lower extreme for tests.
func (e *Engine) LowerExtremeForTest() float64 { return e.cfg.LowerExtreme }

// UpperExtremeForTest exposes the configured upper extreme for tests.
func (e *Engine) UpperExtremeForTest() float64 { return e.cfg.UpperExtreme }
