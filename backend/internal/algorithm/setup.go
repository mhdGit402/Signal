package algorithm

import (
	"time"

	"github.com/google/uuid"

	"github.com/signal-platform/backend/internal/domain"
)

// This file implements setup detection running in parallel with the active
// trade.
//
// The old engine used a single state machine: one `state` field described both
// "is a trade open" and "is a setup forming". Because the setup machine was only
// entered from IDLE, an open trade silently blocked every new setup. Here the
// two lifecycles are separated:
//
//   - the trade lifecycle (`state`, `current`) only consumes exit rules;
//   - each setup walks its own entry sequence and is created, advanced and
//     confirmed regardless of the trade.
//
// Every condition is evaluated against one Input, and every setup advances as
// far as it can within that single event, so a colour reversal and an EMA
// confirmation that both become true on the same candle confirm the setup on
// that candle.

// developing reports whether a setup is still in progress.
//
// A setup that has produced its signal is done: the signal carries its own
// lifecycle from then on, and the setup is kept only as the audit trail of how
// the signal was detected. Terminal() alone cannot express this, because a
// confirmed setup ends in ENTRY_CONFIRMED, which is also the state it is in the
// instant before the signal is created.
func developing(st *domain.Setup) bool {
	return st != nil && !st.State.Terminal() && st.SignalID == nil
}

// Setups returns the developing (non-terminal, not yet confirmed) setups.
func (e *Engine) Setups() []*domain.Setup {
	out := make([]*domain.Setup, 0, len(e.setups))
	for _, st := range e.setups {
		if !developing(st) {
			continue
		}
		cp := *st
		out = append(out, &cp)
	}
	return out
}

// AllSetups returns every setup, including terminal ones, newest last.
func (e *Engine) AllSetups() []*domain.Setup {
	out := make([]*domain.Setup, 0, len(e.setups))
	for _, st := range e.setups {
		cp := *st
		out = append(out, &cp)
	}
	return out
}

// SetupByID looks a setup up by its identifier.
func (e *Engine) SetupByID(id uuid.UUID) *domain.Setup {
	st, ok := e.setupByID[id]
	if !ok {
		return nil
	}
	cp := *st
	return &cp
}

// RestoreSetup re-attaches a developing setup persisted by a previous run so
// recovery continues it instead of starting a new one. It never creates a
// signal and never replays the events that produced it.
func (e *Engine) RestoreSetup(st domain.Setup) bool {
	if !developing(&st) {
		return false
	}
	if st.ID == uuid.Nil {
		return false
	}
	cp := st
	cp.UpdatedAt = time.Now().UTC()
	e.setups = append(e.setups, &cp)
	e.setupByID[cp.ID] = &cp
	if cp.ReversalColor != "" {
		e.setupColors[cp.ID] = cp.ReversalColor
	}
	return true
}

// setupExpiry is how long a developing setup may stay open without progress.
// It exists so a setup that can no longer confirm does not linger forever; it
// adds no trading rule, it only bounds the bookkeeping.
const setupExpiry = 72 * time.Hour

// advanceSetups walks every developing setup one event forward.
func (e *Engine) advanceSetups(in Input) {
	if !e.entryEligible(in) {
		return
	}
	for _, st := range e.setups {
		if !developing(st) {
			continue
		}
		e.advanceSetup(st, in)
	}
	e.pruneSetups(in.Candle.OpenTime)
}

// advanceSetup applies one market-data event to one setup. Conditions are
// latched and evaluated in strategy order; the loop keeps going while the setup
// makes progress, so several conditions can be satisfied on the same event.
func (e *Engine) advanceSetup(st *domain.Setup, in Input) {
	for {
		before := st.State
		switch st.State {
		case domain.SetupWaitingForExtreme:
			e.setupCheckExtreme(st, in)
		case domain.SetupExtremeReached, domain.SetupWaitingForColorReversal:
			e.setupCheckReversal(st, in)
		case domain.SetupColorReversalConfirmed, domain.SetupWaitingForEMA:
			e.setupCheckEMA(st, in)
		}
		if st.State == before || st.State.Terminal() {
			return
		}
		st.UpdatedAt = time.Now().UTC()
	}
}

// setupCheckExtreme records the complete entry into the configured extreme
// area. It is the same qualification the strategy has always used
// (crossedPositive / crossedNegative) and it is independent of the exit
// extreme: the exit rule measures whether the ACTIVE trade has reached its
// opposite extreme, this measures whether a NEW opposite setup has formed.
func (e *Engine) setupCheckExtreme(st *domain.Setup, in Input) {
	// A setup created by the crossing that is being evaluated already latched
	// its extreme: the same candle must not be consumed twice.
	if st.ExtremeTime != nil {
		st.State = domain.SetupExtremeReached
		return
	}
	if st.Direction == domain.Short {
		if !e.crossedNegative(in.HARSIClose) {
			return
		}
	} else if !e.crossedPositive(in.HARSIClose) {
		return
	}
	// The colour latched here is the colour the extreme was detected on. The
	// reversal is only accepted against it, so a reversal on a later candle is
	// measured from the extreme, never from the candle before it.
	t := in.Candle.OpenTime.UTC()
	v := in.HARSIClose
	st.ExtremeTime = &t
	st.ExtremeValue = &v
	if st.Direction == domain.Short {
		st.ExtremeZone = domain.ZoneNegative
	} else {
		st.ExtremeZone = domain.ZonePositive
	}
	st.State = domain.SetupExtremeReached
	e.setupColors[st.ID] = in.HARSIColor
}

// setupCheckReversal latches the first candle whose colour reverts against the
// setup direction. The colour before the reversal is remembered, so a reversal
// is only accepted once per setup.
func (e *Engine) setupCheckReversal(st *domain.Setup, in Input) {
	prev := e.setupColors[st.ID]
	reversed := false
	if st.Direction == domain.Short {
		reversed = isBearish(in.HARSIColor) && isBullish(prev)
	} else {
		reversed = isBullish(in.HARSIColor) && isBearish(prev)
	}
	if !reversed {
		st.State = domain.SetupWaitingForColorReversal
		// The colour that will be compared against is the latest one: a reversal
		// means "the colour just changed", not "the colour differs from the one
		// that armed the setup".
		e.setupColors[st.ID] = in.HARSIColor
		return
	}
	t := in.Candle.OpenTime.UTC()
	v := in.HARSIClose
	st.ReversalTime = &t
	st.ReversalValue = &v
	st.ReversalColor = in.HARSIColor
	st.State = domain.SetupColorReversalConfirmed
	e.setupColors[st.ID] = in.HARSIColor
}

// setupCheckEMA records the entry confirmation. It reads the CT Volume candle
// colour and the price-versus-EMA state from the SAME snapshot the reversal was
// read from, so the two conditions can never disagree about the market state.
func (e *Engine) setupCheckEMA(st *domain.Setup, in Input) {
	if !e.entryConfirmedDirection(st.Direction, in) {
		st.State = domain.SetupWaitingForEMA
		return
	}
	t := in.Candle.OpenTime.UTC()
	price := in.Candle.Close
	ema := in.PriceEMA
	st.EMATime = &t
	st.EMAPrice = &price
	st.EMAValue = &ema
	st.State = domain.SetupEntryConfirmed
}

// entryConfirmedDirection reports whether the CT Volume / EMA confirmation is
// met for a direction, using one snapshot.
func (e *Engine) entryConfirmedDirection(direction domain.Direction, in Input) bool {
	if !in.EMAReady || in.PriceEMA <= 0 {
		return false
	}
	if direction == domain.Short {
		return in.CTColor == "red" && in.Candle.Close < in.PriceEMA
	}
	return in.CTColor == "green" && in.Candle.Close > in.PriceEMA
}

// expireSetup terminates a setup that can no longer confirm.
func (e *Engine) expireSetup(st *domain.Setup, reason string) {
	st.State = domain.SetupExpired
	st.InvalidationReason = reason
	st.UpdatedAt = time.Now().UTC()
	// The map holds the tracked setup itself, so a caller holding a copy must not
	// be able to leave the tracked one developing.
	if tracked, ok := e.setupByID[st.ID]; ok && tracked != st {
		tracked.State = domain.SetupExpired
		tracked.InvalidationReason = reason
		tracked.UpdatedAt = st.UpdatedAt
	}
}

// pruneSetups drops terminal setups older than setupExpiry from memory. History
// is kept by the signal records they produced; nothing is deleted from storage.
func (e *Engine) pruneSetups(now time.Time) {
	if now.IsZero() {
		return
	}
	kept := e.setups[:0]
	for _, st := range e.setups {
		if st.State.Terminal() && now.Sub(st.UpdatedAt) > setupExpiry {
			delete(e.setupByID, st.ID)
			delete(e.setupColors, st.ID)
			continue
		}
		kept = append(kept, st)
	}
	e.setups = kept
}

// newSetup creates a setup for a direction, unless an equivalent one is already
// developing. Repeated ticks on the same candle therefore cannot create
// duplicates.
func (e *Engine) newSetup(direction domain.Direction, in Input, mode string) *domain.Setup {
	for _, st := range e.setups {
		if !developing(st) {
			continue
		}
		if st.Direction == direction {
			return nil
		}
	}
	now := time.Now().UTC()
	src := in.Candle.OpenTime.UTC()
	st := &domain.Setup{
		ID:               uuid.New(),
		Exchange:         e.exchange,
		Symbol:           e.symbol,
		Timeframe:        e.timeframe,
		Direction:        direction,
		State:            domain.SetupWaitingForExtreme,
		EntrySensitivity: e.cfg.EntrySensitivity,
		ExitSensitivity:  e.cfg.ExitSensitivity,
		CreatedAt:        now,
		UpdatedAt:        now,
		CalculationMode:  mode,
		SourceEventTime:  &src,
	}
	if e.boundarySet {
		st.SessionID = e.boundary.SessionID
	}
	e.setups = append(e.setups, st)
	e.setupByID[st.ID] = st
	return st
}

// setupDirections reports which directions a new setup may form in, given the
// active trade. A trade never blocks the OPPOSITE direction; a trade in the
// same direction would be a duplicate of the trade already running.
func (e *Engine) setupDirections() []domain.Direction {
	if e.current != nil && e.current.Status == domain.StatusActive {
		if e.current.Direction == domain.Long {
			return []domain.Direction{domain.Short}
		}
		return []domain.Direction{domain.Long}
	}
	return []domain.Direction{domain.Long, domain.Short}
}

// maybeCreateSetups opens setups for the directions that are eligible on this
// event, independently of any open trade.
//
// A direction that already has a developing setup is skipped: that setup advances
// on the same event in advanceSetups, so the crossing is consumed exactly once and
// a repeated tick on the same candle cannot create a duplicate.
func (e *Engine) maybeCreateSetups(in Input, mode string) {
	if !e.hasPrevOsc {
		return
	}
	for _, dir := range e.setupDirections() {
		var qualifies bool
		if dir == domain.Short {
			qualifies = e.crossedNegative(in.HARSIClose)
		} else {
			qualifies = e.crossedPositive(in.HARSIClose)
		}
		if !qualifies {
			continue
		}
		e.newSetup(dir, in, mode)
	}
}

// confirmReadySetups turns every setup that has satisfied all of its entry
// conditions into a signal. The signal is a normal signal record with its own
// lifecycle; an open trade in the opposite direction is untouched.
func (e *Engine) confirmReadySetups(in Input) {
	for _, st := range e.setups {
		if st.State != domain.SetupEntryConfirmed || st.SignalID != nil {
			continue
		}
		e.confirmSetup(st, in)
	}
}

// confirmSetup creates the signal for a confirmed setup. It is idempotent: a
// setup can produce at most one signal, tracked by SignalID.
func (e *Engine) confirmSetup(st *domain.Setup, in Input) {
	sig := e.buildSetupSignal(st, in)
	sig.ID = uuid.New()
	st.SignalID = &sig.ID
	st.UpdatedAt = time.Now().UTC()
	e.signals = append(e.signals, sig)

	// A confirmed setup is always a signal. It becomes the monitored trade when
	// no trade is open; with a trade already running it is recorded, linked to its
	// setup and flagged, and it is never dropped: detection and trade management
	// are separate lifecycles.
	if e.current == nil || e.current.Status != domain.StatusActive {
		e.current = sig
		e.state = domain.StateWaitingExitExtreme
	} else {
		sig.OpenedWhileActive = true
	}
}

// buildSetupSignal converts a confirmed setup into a signal carrying the
// setup's latched conditions, so the resulting record is auditable.
func (e *Engine) buildSetupSignal(st *domain.Setup, in Input) *domain.Signal {
	now := time.Now().UTC()
	candle := in.Candle
	sig := &domain.Signal{
		Exchange:                 e.exchange,
		Symbol:                   e.symbol,
		Timeframe:                e.timeframe,
		EntrySensitivity:         e.cfg.EntrySensitivity,
		ExitSensitivity:          e.cfg.ExitSensitivity,
		ExitEffectiveSensitivity: e.cfg.ExitSensitivity,
		Direction:                st.Direction,
		Status:                   domain.StatusActive,
		State:                    domain.StateWaitingExitExtreme,
		ExtremeZone:              st.ExtremeZone,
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
		CreatedAt:                now,
		UpdatedAt:                now,
	}
	if st.ExtremeValue != nil {
		sig.ExtremeValue = *st.ExtremeValue
	}
	if st.ExtremeTime != nil {
		sig.ExtremeTime = *st.ExtremeTime
	}
	sig.ReversalTime = st.ReversalTime
	sig.ReversalValue = st.ReversalValue
	sig.ReversalCandle = &candle
	sig.SetupID = &st.ID

	entryTime := candle.OpenTime.UTC()
	entryPrice := candle.Close
	if st.EMATime != nil {
		entryTime = *st.EMATime
	}
	if st.EMAPrice != nil {
		entryPrice = *st.EMAPrice
	}
	sig.EntryTime = &entryTime
	sig.EntryPrice = &entryPrice
	sig.EntryCandle = &candle

	margin := e.cfg.Capital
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
	sig.ConfigSnapshot = map[string]any{
		"entrySensitivity": e.cfg.EntrySensitivity,
		"exitSensitivity":  e.cfg.ExitSensitivity,
		"setupId":          st.ID.String(),
		"calculationMode":  st.CalculationMode,
	}
	if e.boundarySet {
		sig.SessionID = e.boundary.SessionID
		sig.GenerationMode = domain.GenerationModeForward
		generatedAt := now
		sig.GeneratedAt = &generatedAt
		sourceTime := e.boundary.SourceTime(candle)
		sig.SourceEventTime = &sourceTime
	}
	return sig
}
