package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/signal-platform/backend/internal/domain"
)

const signalColumns = `id, exchange_code, symbol, timeframe, entry_sensitivity, exit_sensitivity,
	direction, status, state, extreme_zone,
	extreme_value, extreme_time, COALESCE(extreme_candle,'null'::jsonb),
	reversal_time, reversal_value, COALESCE(reversal_candle,'null'::jsonb),
	entry_time, entry_price, COALESCE(entry_candle,'null'::jsonb),
	exit_extreme_time, exit_extreme_value, exit_reversal_time, exit_time, exit_price, COALESCE(exit_candle,'null'::jsonb),
	COALESCE(exit_reason,''), COALESCE(invalidation_reason,''),
	last_price, unrealized_pnl, realized_pnl, pnl_pct, quantity, margin, leverage, fees, capital,
	rsi_length, open_smoothing, ct_ma_length, upper_band, upper_extreme, lower_band, lower_extreme,
	COALESCE(config_snapshot,'{}'::jsonb), config_hash,
	COALESCE(session_id,''), COALESCE(generation_mode,''), generated_at, source_event_time,
	COALESCE(exit_effective_sensitivity,''), COALESCE(exit_detected_zone,''), exit_threshold,
	exit_observed_oscillator, exit_observed_price, COALESCE(exit_trigger,''), COALESCE(exit_calculation_mode,''),
	exit_event_time, setup_id, opened_while_active,
	created_at, updated_at`

func decodeCandle(raw []byte) *domain.Candle {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var c domain.Candle
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil
	}
	return &c
}

func jsonValue(v any) any {
	if v == nil {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	if string(raw) == "null" {
		return nil
	}
	return string(raw)
}

func scanSignal(row interface{ Scan(...any) error }) (domain.Signal, error) {
	var s domain.Signal
	var direction, status, state, zone string
	var extremeCandle, reversalCandle, entryCandle, exitCandle []byte
	var cfgRaw []byte
	if err := row.Scan(
		&s.ID, &s.Exchange, &s.Symbol, &s.Timeframe, &s.EntrySensitivity, &s.ExitSensitivity,
		&direction, &status, &state, &zone,
		&s.ExtremeValue, &s.ExtremeTime, &extremeCandle,
		&s.ReversalTime, &s.ReversalValue, &reversalCandle,
		&s.EntryTime, &s.EntryPrice, &entryCandle,
		&s.ExitExtremeTime, &s.ExitExtremeValue, &s.ExitReversalTime, &s.ExitTime, &s.ExitPrice, &exitCandle,
		&s.ExitReason, &s.InvalidationReason, &s.LastPrice, &s.UnrealizedPnL, &s.RealizedPnL, &s.PnLPct,
		&s.Quantity, &s.Margin, &s.Leverage, &s.Fees, &s.Capital,
		&s.RSILength, &s.OpenSmoothing, &s.CTMALength, &s.UpperBand, &s.UpperExtreme, &s.LowerBand, &s.LowerExtreme,
		&cfgRaw, &s.ConfigHash,
		&s.SessionID, &s.GenerationMode, &s.GeneratedAt, &s.SourceEventTime,
		&s.ExitEffectiveSensitivity, &s.ExitDetectedZone, &s.ExitThreshold,
		&s.ExitObservedOscillator, &s.ExitObservedPrice, &s.ExitTrigger, &s.ExitCalculationMode,
		&s.ExitEventTime, &s.SetupID, &s.OpenedWhileActive,
		&s.CreatedAt, &s.UpdatedAt,
	); err != nil {
		return s, err
	}
	s.Direction = domain.Direction(direction)
	s.Status = domain.SignalStatus(status)
	s.State = domain.SignalState(state)
	s.ExtremeZone = domain.Zone(zone)
	s.ExtremeCandle = decodeCandle(extremeCandle)
	s.ReversalCandle = decodeCandle(reversalCandle)
	s.EntryCandle = decodeCandle(entryCandle)
	s.ExitCandle = decodeCandle(exitCandle)
	_ = json.Unmarshal(cfgRaw, &s.ConfigSnapshot)
	return s, nil
}

// UpsertSignal persists a signal snapshot and its lifecycle events. The unique
// setup key makes rolling live recomputation idempotent.
func (s *Store) UpsertSignal(ctx context.Context, sig *domain.Signal, events []domain.SignalEvent) (uuid.UUID, error) {
	if sig.ID == uuid.Nil {
		sig.ID = uuid.New()
	}
	cfgRaw, _ := json.Marshal(sig.ConfigSnapshot)
	var id uuid.UUID
	err := s.pool.QueryRow(ctx, `INSERT INTO signals (
			id, exchange_code, symbol, timeframe, entry_sensitivity, exit_sensitivity,
			direction, status, state, extreme_zone,
			extreme_value, extreme_time, extreme_candle, reversal_time, reversal_value, reversal_candle,
			entry_time, entry_price, entry_candle, exit_extreme_time, exit_extreme_value, exit_reversal_time,
			exit_time, exit_price, exit_candle, exit_reason, invalidation_reason, last_price, unrealized_pnl, realized_pnl,
			pnl_pct, quantity, margin, leverage, fees, capital, rsi_length, open_smoothing, ct_ma_length,
			upper_band, upper_extreme, lower_band, lower_extreme, config_snapshot, config_hash,
			session_id, generation_mode, generated_at, source_event_time,
			exit_effective_sensitivity, exit_detected_zone, exit_threshold, exit_observed_oscillator,
			exit_observed_price, exit_trigger, exit_calculation_mode, exit_event_time,
			setup_id, opened_while_active
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,
			$26,$27,$28,$29,$30,$31,$32,$33,$34,$35,$36,$37,$38,$39,$40,$41,$42,$43,$44::jsonb,$45,
			$46,$47,$48,$49,$50,$51,$52,$53,$54,$55,$56,$57,$58,$59
		)
		ON CONFLICT (exchange_code, symbol, timeframe, direction, extreme_time, config_hash) DO UPDATE SET
			entry_sensitivity=EXCLUDED.entry_sensitivity, exit_sensitivity=EXCLUDED.exit_sensitivity,
			status=EXCLUDED.status, state=EXCLUDED.state,
			extreme_zone=EXCLUDED.extreme_zone, extreme_value=EXCLUDED.extreme_value,
			extreme_candle=EXCLUDED.extreme_candle, reversal_time=EXCLUDED.reversal_time,
			reversal_value=EXCLUDED.reversal_value, reversal_candle=EXCLUDED.reversal_candle,
			entry_time=EXCLUDED.entry_time, entry_price=EXCLUDED.entry_price, entry_candle=EXCLUDED.entry_candle,
			exit_extreme_time=EXCLUDED.exit_extreme_time, exit_extreme_value=EXCLUDED.exit_extreme_value,
			exit_reversal_time=EXCLUDED.exit_reversal_time, exit_time=EXCLUDED.exit_time, exit_price=EXCLUDED.exit_price,
			exit_candle=EXCLUDED.exit_candle, exit_reason=EXCLUDED.exit_reason,
			invalidation_reason=EXCLUDED.invalidation_reason,
			realized_pnl=EXCLUDED.realized_pnl, pnl_pct=EXCLUDED.pnl_pct, quantity=EXCLUDED.quantity,
			margin=EXCLUDED.margin, leverage=EXCLUDED.leverage, fees=EXCLUDED.fees, capital=EXCLUDED.capital,
			rsi_length=EXCLUDED.rsi_length, open_smoothing=EXCLUDED.open_smoothing, ct_ma_length=EXCLUDED.ct_ma_length,
			upper_band=EXCLUDED.upper_band, upper_extreme=EXCLUDED.upper_extreme,
			lower_band=EXCLUDED.lower_band, lower_extreme=EXCLUDED.lower_extreme,
			config_snapshot=EXCLUDED.config_snapshot, updated_at=NOW(),
			-- Provenance is written once: a row keeps the session, mode and event that
			-- first produced it, so recovery and later lifecycle updates can never
			-- relabel an existing signal or turn a legacy row into a forward one.
			session_id=COALESCE(signals.session_id, EXCLUDED.session_id),
			generation_mode=COALESCE(signals.generation_mode, EXCLUDED.generation_mode),
			generated_at=COALESCE(signals.generated_at, EXCLUDED.generated_at),
			source_event_time=COALESCE(signals.source_event_time, EXCLUDED.source_event_time),
			-- The captured sensitivity is written once, like the rest of the
			-- provenance: a later lifecycle update may never relabel how an open
			-- trade's exit was configured when it was created.
			exit_effective_sensitivity=COALESCE(signals.exit_effective_sensitivity, EXCLUDED.exit_effective_sensitivity),
			exit_detected_zone=COALESCE(EXCLUDED.exit_detected_zone, signals.exit_detected_zone),
			exit_threshold=COALESCE(EXCLUDED.exit_threshold, signals.exit_threshold),
			exit_observed_oscillator=COALESCE(EXCLUDED.exit_observed_oscillator, signals.exit_observed_oscillator),
			exit_observed_price=COALESCE(EXCLUDED.exit_observed_price, signals.exit_observed_price),
			exit_trigger=COALESCE(EXCLUDED.exit_trigger, signals.exit_trigger),
			exit_calculation_mode=COALESCE(EXCLUDED.exit_calculation_mode, signals.exit_calculation_mode),
			exit_event_time=COALESCE(EXCLUDED.exit_event_time, signals.exit_event_time),
			-- A signal keeps the setup that produced it, and the flag that says it
			-- was confirmed while another trade was open. Both are written once.
			setup_id=COALESCE(signals.setup_id, EXCLUDED.setup_id),
			opened_while_active=signals.opened_while_active OR EXCLUDED.opened_while_active
		RETURNING id`,
		sig.ID, sig.Exchange, sig.Symbol, sig.Timeframe, sig.EntrySensitivity, sig.ExitSensitivity,
		sig.Direction, sig.Status, sig.State, sig.ExtremeZone,
		sig.ExtremeValue, sig.ExtremeTime, jsonValue(sig.ExtremeCandle), sig.ReversalTime, sig.ReversalValue, jsonValue(sig.ReversalCandle),
		sig.EntryTime, sig.EntryPrice, jsonValue(sig.EntryCandle), sig.ExitExtremeTime, sig.ExitExtremeValue, sig.ExitReversalTime,
		sig.ExitTime, sig.ExitPrice, jsonValue(sig.ExitCandle), nullIfEmpty(sig.ExitReason),
		nullIfEmpty(sig.InvalidationReason), sig.LastPrice, sig.UnrealizedPnL,
		sig.RealizedPnL, sig.PnLPct, sig.Quantity, sig.Margin, sig.Leverage, sig.Fees, sig.Capital,
		sig.RSILength, sig.OpenSmoothing, sig.CTMALength, sig.UpperBand, sig.UpperExtreme, sig.LowerBand, sig.LowerExtreme,
		string(cfgRaw), sig.ConfigHash,
		nullIfEmpty(sig.SessionID), nullIfEmpty(sig.GenerationMode), sig.GeneratedAt, sig.SourceEventTime,
		nullIfEmpty(sig.ExitEffectiveSensitivity), nullIfEmpty(sig.ExitDetectedZone), sig.ExitThreshold,
		sig.ExitObservedOscillator, sig.ExitObservedPrice, nullIfEmpty(sig.ExitTrigger),
		nullIfEmpty(sig.ExitCalculationMode), sig.ExitEventTime,
		sig.SetupID, sig.OpenedWhileActive).Scan(&id)
	if err != nil {
		return uuid.Nil, err
	}
	sig.ID = id
	for _, ev := range events {
		if ev.CandleTime.IsZero() {
			continue
		}
		payload, _ := json.Marshal(ev.Payload)
		if len(payload) == 0 {
			payload = []byte("{}")
		}
		_, err := s.pool.Exec(ctx, `INSERT INTO signal_events
			(signal_id, event_type, from_state, to_state, candle_time, price, oscillator_value, message, payload)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::jsonb)
			ON CONFLICT (signal_id, event_type, candle_time) DO NOTHING`,
			id, ev.EventType, nullIfEmpty(ev.FromState), nullIfEmpty(ev.ToState), ev.CandleTime,
			ev.Price, ev.OscillatorValue, nullIfEmpty(ev.Message), string(payload))
		if err != nil {
			return id, fmt.Errorf("insert signal event: %w", err)
		}
	}
	return id, nil
}

func nullIfEmpty(v string) any {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	return v
}

type SignalFilter struct {
	Exchange         string
	Symbol           string
	Timeframe        string
	EntrySensitivity string
	ExitSensitivity  string
	Direction        string
	Statuses         []string
	From             *time.Time
	To               *time.Time
	// Scope selects which generation history is returned. Empty means
	// SignalHistoryScopeForward: genuine forward-only signals from the running
	// session. See ScopeWhere for the full semantics.
	Scope     string
	SessionID string
	Limit     int
	Offset    int
}

// ScopeWhere returns the SQL predicate (and its arguments) for a history scope.
// It is exported for tests and for callers that need the exact same predicate.
func ScopeWhere(scope, sessionID string) (string, []any) {
	switch strings.ToLower(strings.TrimSpace(scope)) {
	case "", domain.SignalHistoryScopeForward:
		return "generation_mode = $1", []any{domain.GenerationModeForward}
	case domain.SignalHistoryScopeAll:
		return "1=1", nil
	case domain.SignalHistoryScopeLegacy:
		return "(generation_mode IS NULL OR generation_mode = $1)", []any{domain.GenerationModeLegacy}
	case "session":
		if strings.TrimSpace(sessionID) == "" {
			// A session scope without a session cannot match anything.
			return "1=0", nil
		}
		return "session_id = $1", []any{sessionID}
	}
	return "1=0", nil
}

func buildSignalWhere(f SignalFilter) (string, []any) {
	var clauses []string
	var args []any
	add := func(clause string, value any) {
		args = append(args, value)
		clauses = append(clauses, fmt.Sprintf(clause, len(args)))
	}
	scopeClause, scopeArgs := ScopeWhere(f.Scope, f.SessionID)
	if scopeClause != "1=1" && scopeClause != "1=0" {
		// Re-number the scope placeholder to follow whatever came before.
		args = append(args, scopeArgs...)
		clauses = append(clauses, strings.Replace(scopeClause, "$1", fmt.Sprintf("$%d", len(args)), 1))
	} else if scopeClause == "1=0" {
		clauses = append(clauses, "1=0")
	}
	if f.Exchange != "" {
		add("exchange_code = $%d", f.Exchange)
	}
	if f.Symbol != "" {
		add("symbol = $%d", f.Symbol)
	}
	if f.Timeframe != "" {
		add("timeframe = $%d", f.Timeframe)
	}
	if f.EntrySensitivity != "" {
		add("entry_sensitivity = $%d", f.EntrySensitivity)
	}
	if f.ExitSensitivity != "" {
		add("exit_sensitivity = $%d", f.ExitSensitivity)
	}
	if f.Direction != "" {
		add("direction = $%d", f.Direction)
	}
	if len(f.Statuses) > 0 {
		add("status = ANY($%d)", f.Statuses)
	}
	if f.From != nil {
		add("extreme_time >= $%d", *f.From)
	}
	if f.To != nil {
		add("extreme_time <= $%d", *f.To)
	}
	if len(clauses) == 0 {
		return "1=1", args
	}
	return strings.Join(clauses, " AND "), args
}

func (s *Store) ListSignals(ctx context.Context, f SignalFilter) ([]domain.Signal, int, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 50
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	where, args := buildSignalWhere(f)
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT COUNT(*) FROM signals WHERE "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	query := fmt.Sprintf("SELECT %s FROM signals WHERE %s ORDER BY extreme_time DESC, created_at DESC LIMIT $%d OFFSET $%d",
		signalColumns, where, len(args)+1, len(args)+2)
	args = append(args, f.Limit, f.Offset)
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []domain.Signal
	for rows.Next() {
		sig, err := scanSignal(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, sig)
	}
	return out, total, rows.Err()
}

func (s *Store) ListActiveSignals(ctx context.Context) ([]domain.Signal, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+signalColumns+` FROM signals
		WHERE status IN ('EXTREME_DETECTED','WAITING_REVERSAL','WAITING_CONFIRMATION','CONFIRMED','ACTIVE')
		ORDER BY updated_at DESC LIMIT 200`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Signal
	for rows.Next() {
		sig, err := scanSignal(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sig)
	}
	return out, rows.Err()
}

func (s *Store) GetSignal(ctx context.Context, id uuid.UUID) (domain.Signal, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+signalColumns+` FROM signals WHERE id=$1`, id)
	sig, err := scanSignal(row)
	if err != nil {
		return sig, err
	}
	rows, err := s.pool.Query(ctx, `SELECT id, signal_id, event_type, COALESCE(from_state,''), COALESCE(to_state,''),
		candle_time, price, oscillator_value, COALESCE(message,''), payload, created_at
		FROM signal_events WHERE signal_id=$1 ORDER BY candle_time ASC, id ASC`, id)
	if err != nil {
		return sig, err
	}
	defer rows.Close()
	for rows.Next() {
		var ev domain.SignalEvent
		var payload []byte
		if err := rows.Scan(&ev.ID, &ev.SignalID, &ev.EventType, &ev.FromState, &ev.ToState, &ev.CandleTime,
			&ev.Price, &ev.OscillatorValue, &ev.Message, &payload, &ev.CreatedAt); err != nil {
			return sig, err
		}
		_ = json.Unmarshal(payload, &ev.Payload)
		sig.Events = append(sig.Events, ev)
	}
	return sig, rows.Err()
}

func (s *Store) UpdateSignalEvaluation(ctx context.Context, id uuid.UUID, lastPrice, unrealized, pnlPct float64) error {
	_, err := s.pool.Exec(ctx, `UPDATE signals SET last_price=$2, unrealized_pnl=$3, pnl_pct=$4, updated_at=NOW()
		WHERE id=$1 AND status='ACTIVE'`, id, lastPrice, unrealized, pnlPct)
	return err
}

func (s *Store) CountSignals(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM signals`).Scan(&n)
	return n, err
}

// CountSignalsByMode reports how many rows belong to each generation mode. Used
// to describe history composition without loading any rows.
func (s *Store) CountSignalsByMode(ctx context.Context) (map[string]int, error) {
	rows, err := s.pool.Query(ctx, `SELECT COALESCE(generation_mode,''), COUNT(*) FROM signals GROUP BY 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var mode string
		var n int
		if err := rows.Scan(&mode, &n); err != nil {
			return nil, err
		}
		if mode == "" {
			mode = domain.GenerationModeLegacy
		}
		out[mode] += n
	}
	return out, rows.Err()
}

// SymbolEnabled reports whether a symbol is part of the configured trading
// pair registry. Used to validate optional history filters.
func (s *Store) SymbolEnabled(ctx context.Context, symbol string) (bool, error) {
	var exists bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM trading_pairs WHERE symbol=$1 AND enabled)`, symbol).Scan(&exists)
	return exists, err
}

// SummarizeSignals computes the filtered history summary from exactly the same
// predicate as ListSignals. Open signals are deliberately excluded from
// completed-trade metrics so that count and PnL figures remain consistent.
func (s *Store) SummarizeSignals(ctx context.Context, f SignalFilter) (domain.SignalSummary, error) {
	where, args := buildSignalWhere(f)
	var out domain.SignalSummary
	err := s.pool.QueryRow(ctx, `SELECT
		COUNT(*),
		COUNT(*) FILTER (WHERE entry_price IS NOT NULL),
		COUNT(*) FILTER (WHERE status='COMPLETED'),
		COUNT(*) FILTER (WHERE status IN ('EXTREME_DETECTED','WAITING_REVERSAL','WAITING_CONFIRMATION','CONFIRMED','ACTIVE')),
		COUNT(*) FILTER (WHERE status='COMPLETED' AND realized_pnl > 0),
		COUNT(*) FILTER (WHERE status='COMPLETED' AND realized_pnl < 0),
		COUNT(*) FILTER (WHERE status='COMPLETED' AND realized_pnl = 0),
		COALESCE(SUM(realized_pnl) FILTER (WHERE status='COMPLETED'), 0),
		COALESCE(AVG(realized_pnl) FILTER (WHERE status='COMPLETED'), 0),
		COALESCE(AVG(realized_pnl) FILTER (WHERE status='COMPLETED' AND realized_pnl > 0), 0),
		COALESCE(AVG(realized_pnl) FILTER (WHERE status='COMPLETED' AND realized_pnl < 0), 0),
		COALESCE(AVG(EXTRACT(EPOCH FROM (exit_time - entry_time))) FILTER (WHERE status='COMPLETED' AND exit_time IS NOT NULL AND entry_time IS NOT NULL), 0),
		COUNT(*) FILTER (WHERE direction='LONG'),
		COUNT(*) FILTER (WHERE direction='SHORT'),
		COUNT(*) FILTER (WHERE status='COMPLETED' AND exit_reason IN ('LIQUIDATION','LIQUIDATED')),
		COALESCE(SUM(fees) FILTER (WHERE status='COMPLETED'), 0)
		FROM signals WHERE `+where, args...).Scan(
		&out.TotalSignals, &out.ConfirmedEntries, &out.Completed, &out.Open,
		&out.Wins, &out.Losses, &out.Breakeven,
		&out.TotalRealizedPnL, &out.AverageRealizedPnL, &out.AverageWin, &out.AverageLoss,
		&out.AverageDurationSec, &out.LongSignals, &out.ShortSignals, &out.Liquidated, &out.TotalFees,
	)
	if err != nil {
		return out, err
	}
	if out.Completed > 0 {
		out.WinRate = float64(out.Wins) / float64(out.Completed) * 100
	}
	return out, nil
}

// Ensure interface use of pgx rows keeps the import meaningful if build tags change.
var _ = pgx.ErrNoRows
