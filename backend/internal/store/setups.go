package store

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/signal-platform/backend/internal/domain"
)

// setupSelectColumns is the SELECT list. COALESCE may only appear here: an
// INSERT column list takes bare column names.
const setupSelectColumns = `id, exchange, symbol, timeframe, direction, state,
	COALESCE(entry_sensitivity,''), COALESCE(exit_sensitivity,''),
	created_at, updated_at,
	extreme_time, COALESCE(extreme_zone,''), extreme_value,
	reversal_time, COALESCE(reversal_color,''), reversal_value,
	ema_time, ema_price, ema_value,
	COALESCE(calculation_mode,''), signal_id, COALESCE(invalidation_reason,''),
	source_event_time, COALESCE(session_id,'')`

// setupInsertColumns is the INSERT column list: bare names, in the same order as
// setupSelectColumns.
const setupInsertColumns = `id, exchange, symbol, timeframe, direction, state,
	entry_sensitivity, exit_sensitivity,
	created_at, updated_at,
	extreme_time, extreme_zone, extreme_value,
	reversal_time, reversal_color, reversal_value,
	ema_time, ema_price, ema_value,
	calculation_mode, signal_id, invalidation_reason,
	source_event_time, session_id`

func scanSetup(row interface{ Scan(...any) error }) (domain.Setup, error) {
	var st domain.Setup
	var direction, state, zone string
	if err := row.Scan(
		&st.ID, &st.Exchange, &st.Symbol, &st.Timeframe, &direction, &state,
		&st.EntrySensitivity, &st.ExitSensitivity,
		&st.CreatedAt, &st.UpdatedAt,
		&st.ExtremeTime, &zone, &st.ExtremeValue,
		&st.ReversalTime, &st.ReversalColor, &st.ReversalValue,
		&st.EMATime, &st.EMAPrice, &st.EMAValue,
		&st.CalculationMode, &st.SignalID, &st.InvalidationReason,
		&st.SourceEventTime, &st.SessionID,
	); err != nil {
		return st, err
	}
	st.Direction = domain.Direction(direction)
	st.State = domain.SetupState(state)
	st.ExtremeZone = domain.Zone(zone)
	return st, nil
}

// UpsertSetup persists the full state of a developing setup. Every latched
// condition is written as it is: a condition that is already set is never
// cleared, so a restart can only continue a setup, never restart it.
func (s *Store) UpsertSetup(ctx context.Context, st *domain.Setup) error {
	if st == nil || st.ID == uuid.Nil {
		return nil
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO setups (`+setupInsertColumns+`)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,
			$20,$21,$22,$23,$24,$25)
		ON CONFLICT (id) DO UPDATE SET
			state=EXCLUDED.state,
			entry_sensitivity=EXCLUDED.entry_sensitivity,
			exit_sensitivity=EXCLUDED.exit_sensitivity,
			updated_at=EXCLUDED.updated_at,
			extreme_time=COALESCE(EXCLUDED.extreme_time, setups.extreme_time),
			extreme_zone=COALESCE(NULLIF(EXCLUDED.extreme_zone,''), setups.extreme_zone),
			extreme_value=COALESCE(EXCLUDED.extreme_value, setups.extreme_value),
			reversal_time=COALESCE(EXCLUDED.reversal_time, setups.reversal_time),
			reversal_color=COALESCE(NULLIF(EXCLUDED.reversal_color,''), setups.reversal_color),
			reversal_value=COALESCE(EXCLUDED.reversal_value, setups.reversal_value),
			ema_time=COALESCE(EXCLUDED.ema_time, setups.ema_time),
			ema_price=COALESCE(EXCLUDED.ema_price, setups.ema_price),
			ema_value=COALESCE(EXCLUDED.ema_value, setups.ema_value),
			calculation_mode=COALESCE(NULLIF(EXCLUDED.calculation_mode,''), setups.calculation_mode),
			signal_id=COALESCE(setups.signal_id, EXCLUDED.signal_id),
			invalidation_reason=COALESCE(NULLIF(EXCLUDED.invalidation_reason,''), setups.invalidation_reason),
			source_event_time=COALESCE(setups.source_event_time, EXCLUDED.source_event_time),
			session_id=COALESCE(setups.session_id, EXCLUDED.session_id)`,
		st.ID, st.Exchange, st.Symbol, st.Timeframe, string(st.Direction), string(st.State),
		nullIfEmpty(st.EntrySensitivity), nullIfEmpty(st.ExitSensitivity),
		st.CreatedAt, st.UpdatedAt,
		st.ExtremeTime, nullIfEmpty(string(st.ExtremeZone)), st.ExtremeValue,
		st.ReversalTime, nullIfEmpty(st.ReversalColor), st.ReversalValue,
		st.EMATime, st.EMAPrice, st.EMAValue,
		nullIfEmpty(st.CalculationMode), st.SignalID, nullIfEmpty(st.InvalidationReason),
		st.SourceEventTime, nullIfEmpty(st.SessionID))
	return err
}

// DevelopingSetups returns every setup that has not reached a terminal state,
// oldest first, so recovery can continue them in the order they formed.
func (s *Store) DevelopingSetups(ctx context.Context) ([]domain.Setup, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+setupSelectColumns+` FROM setups
		WHERE state NOT IN ($1,$2) ORDER BY created_at`,
		string(domain.SetupInvalidated), string(domain.SetupExpired))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Setup
	for rows.Next() {
		st, err := scanSetup(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// SetupsFor returns the setups recorded for one stream, newest first. Terminal
// setups are included: they are the audit trail of the detections that did not
// become signals.
func (s *Store) SetupsFor(ctx context.Context, exchange, symbol, timeframe string, limit int) ([]domain.Setup, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `SELECT `+setupSelectColumns+` FROM setups
		WHERE exchange=$1 AND symbol=$2 AND timeframe=$3
		ORDER BY created_at DESC LIMIT $4`, exchange, symbol, timeframe, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Setup
	for rows.Next() {
		st, err := scanSetup(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// SetupStats counts setups by state for one stream, for the diagnostics panel.
func (s *Store) SetupStats(ctx context.Context, exchange, symbol, timeframe string, since time.Time) (map[string]int, error) {
	rows, err := s.pool.Query(ctx, `SELECT state, COUNT(*) FROM setups
		WHERE exchange=$1 AND symbol=$2 AND timeframe=$3 AND created_at >= $4
		GROUP BY state`, exchange, symbol, timeframe, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var state string
		var n int
		if err := rows.Scan(&state, &n); err != nil {
			return nil, err
		}
		out[state] = n
	}
	return out, rows.Err()
}
