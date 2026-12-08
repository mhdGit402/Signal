package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/signal-platform/backend/internal/domain"
)

type Store struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

func (s *Store) Pool() *pgxpool.Pool { return s.pool }

func (s *Store) ListExchanges(ctx context.Context) ([]domain.Exchange, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, code, name, enabled, metadata, created_at, updated_at FROM exchanges ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Exchange
	for rows.Next() {
		var e domain.Exchange
		var meta []byte
		if err := rows.Scan(&e.ID, &e.Code, &e.Name, &e.Enabled, &meta, &e.CreatedAt, &e.UpdatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(meta, &e.Metadata)
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) SetExchangeEnabled(ctx context.Context, code string, enabled bool) error {
	tag, err := s.pool.Exec(ctx, `UPDATE exchanges SET enabled=$2, updated_at=NOW() WHERE code=$1`, code, enabled)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("exchange %q not found", code)
	}
	return nil
}

func (s *Store) ListPairs(ctx context.Context) ([]domain.TradingPair, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, symbol, base_asset, quote_asset, enabled, created_at, updated_at FROM trading_pairs ORDER BY symbol`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.TradingPair
	for rows.Next() {
		var p domain.TradingPair
		if err := rows.Scan(&p.ID, &p.Symbol, &p.BaseAsset, &p.QuoteAsset, &p.Enabled, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) GetLiveConfig(ctx context.Context) (domain.LiveConfig, error) {
	var c domain.LiveConfig
	err := s.pool.QueryRow(ctx, `SELECT exchange_code, symbol, timeframes, entry_sensitivity, exit_sensitivity,
		rsi_length, open_smoothing, ct_ma_length, ct_ma_type, data_mode, upper_band, upper_extreme,
		lower_band, lower_extreme, capital, leverage, fee_rate, updated_at
		FROM algorithm_configs WHERE scope='live' ORDER BY created_at LIMIT 1`).Scan(
		&c.Exchange, &c.Symbol, &c.Timeframes, &c.EntrySensitivity, &c.ExitSensitivity,
		&c.RSILength, &c.OpenSmoothing, &c.CTMALength, &c.CTMAType, &c.DataMode,
		&c.UpperBand, &c.UpperExtreme, &c.LowerBand, &c.LowerExtreme,
		&c.Capital, &c.Leverage, &c.FeeRate, &c.UpdatedAt,
	)
	if err != nil {
		return c, err
	}
	if len(c.Timeframes) == 0 {
		c.Timeframes = []string{domain.Timeframe1m, domain.Timeframe5m, domain.Timeframe15m}
	}
	return c, nil
}

func (s *Store) SaveLiveConfig(ctx context.Context, c domain.LiveConfig) (domain.LiveConfig, error) {
	err := s.pool.QueryRow(ctx, `UPDATE algorithm_configs SET
		exchange_code=$1, symbol=$2, timeframes=$3, entry_sensitivity=$4, exit_sensitivity=$5,
		rsi_length=$6, open_smoothing=$7, ct_ma_length=$8, ct_ma_type=$9, data_mode=$10,
		upper_band=$11, upper_extreme=$12, lower_band=$13, lower_extreme=$14,
		capital=$15, leverage=$16, fee_rate=$17, updated_at=NOW()
		WHERE scope='live' RETURNING updated_at`,
		c.Exchange, c.Symbol, c.Timeframes, c.EntrySensitivity, c.ExitSensitivity,
		c.RSILength, c.OpenSmoothing, c.CTMALength, c.CTMAType, c.DataMode,
		c.UpperBand, c.UpperExtreme, c.LowerBand, c.LowerExtreme,
		c.Capital, c.Leverage, c.FeeRate).Scan(&c.UpdatedAt)
	if err != nil {
		return c, err
	}
	return s.GetLiveConfig(ctx)
}

func (s *Store) GetBacktestPreset(ctx context.Context) (map[string]any, error) {
	var raw []byte
	err := s.pool.QueryRow(ctx, `SELECT config FROM backtest_configs WHERE is_default ORDER BY created_at LIMIT 1`).Scan(&raw)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) SaveBacktestPreset(ctx context.Context, cfg any) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `UPDATE backtest_configs SET config=$1::jsonb, updated_at=NOW() WHERE is_default`, string(raw))
	return err
}

func (s *Store) UpsertCandles(ctx context.Context, candles []domain.Candle) error {
	if len(candles) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	for _, c := range candles {
		batch.Queue(`INSERT INTO candles
			(exchange_code, symbol, timeframe, open_time, close_time, open, high, low, close, volume, closed)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
			ON CONFLICT (exchange_code, symbol, timeframe, open_time) DO UPDATE SET
				close_time=EXCLUDED.close_time, open=EXCLUDED.open, high=EXCLUDED.high, low=EXCLUDED.low,
				close=EXCLUDED.close, volume=EXCLUDED.volume, closed=EXCLUDED.closed`,
			c.Exchange, c.Symbol, c.Timeframe, c.OpenTime, c.CloseTime, c.Open, c.High, c.Low, c.Close, c.Volume, c.Closed)
	}
	br := s.pool.SendBatch(ctx, batch)
	defer br.Close()
	for range candles {
		if _, err := br.Exec(); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) GetCandles(ctx context.Context, exchange, symbol, timeframe string, start, end time.Time, limit int) ([]domain.Candle, error) {
	if limit <= 0 || limit > 5000 {
		limit = 1000
	}
	rows, err := s.pool.Query(ctx, `SELECT exchange_code, symbol, timeframe, open_time, close_time, open, high, low, close, volume, closed
		FROM candles WHERE exchange_code=$1 AND symbol=$2 AND timeframe=$3 AND open_time >= $4 AND open_time <= $5
		ORDER BY open_time ASC LIMIT $6`, exchange, symbol, timeframe, start, end, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Candle
	for rows.Next() {
		var c domain.Candle
		if err := rows.Scan(&c.Exchange, &c.Symbol, &c.Timeframe, &c.OpenTime, &c.CloseTime, &c.Open, &c.High, &c.Low, &c.Close, &c.Volume, &c.Closed); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) SaveLiveState(ctx context.Context, exchange, symbol, timeframe string, lastClosed time.Time, state any) error {
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `INSERT INTO live_states (exchange_code, symbol, timeframe, last_closed_time, state, updated_at)
		VALUES ($1,$2,$3,$4,$5::jsonb,NOW())
		ON CONFLICT (exchange_code, symbol, timeframe) DO UPDATE SET
			last_closed_time=EXCLUDED.last_closed_time, state=EXCLUDED.state, updated_at=NOW()`,
		exchange, symbol, timeframe, lastClosed, string(raw))
	return err
}

func (s *Store) CreateBacktest(ctx context.Context, bt *domain.Backtest) error {
	raw, err := json.Marshal(bt.ConfigSnapshot)
	if err != nil {
		return err
	}
	bt.ID = uuid.New()
	bt.CreatedAt = time.Now().UTC()
	_, err = s.pool.Exec(ctx, `INSERT INTO backtests
		(id, status, progress, exchange_code, symbol, timeframe, entry_sensitivity, exit_sensitivity,
		 capital_mode, start_time, end_time, timezone, initial_capital, leverage, fee_rate,
		 rsi_length, open_smoothing, ct_ma_length, config_snapshot)
		VALUES ($1,'pending',0,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17::jsonb)`,
		bt.ID, bt.Exchange, bt.Symbol, bt.Timeframe, bt.EntrySensitivity, bt.ExitSensitivity,
		bt.CapitalMode, bt.StartTime, bt.EndTime, bt.Timezone,
		bt.InitialCapital, bt.Leverage, bt.FeeRate, bt.RSILength, bt.OpenSmoothing, bt.CTMALength, string(raw))
	return err
}

func (s *Store) StartBacktest(ctx context.Context, id uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `UPDATE backtests SET status='running', started_at=NOW(), progress=1, error=NULL WHERE id=$1`, id)
	return err
}

func (s *Store) UpdateBacktestProgress(ctx context.Context, id uuid.UUID, progress, processed int) error {
	if progress < 1 {
		progress = 1
	}
	if progress > 99 {
		progress = 99
	}
	_, err := s.pool.Exec(ctx, `UPDATE backtests SET progress=$2, candles_processed=$3 WHERE id=$1`, id, progress, processed)
	return err
}

func (s *Store) FailBacktest(ctx context.Context, id uuid.UUID, msg string) error {
	_, err := s.pool.Exec(ctx, `UPDATE backtests SET status='failed', error=$2, completed_at=NOW() WHERE id=$1`, id, msg)
	return err
}

func (s *Store) FailInterruptedBacktests(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `UPDATE backtests SET status='failed',
		error='server restarted before the backtest completed', completed_at=NOW()
		WHERE status IN ('pending','running')`)
	return err
}

func (s *Store) CompleteBacktest(ctx context.Context, id uuid.UUID, summary domain.BacktestSummary, trades []domain.BacktestTrade, candlesProcessed int) error {
	rawSummary, err := json.Marshal(summary)
	if err != nil {
		return err
	}
	return pgxTx(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE backtests SET status='completed', progress=100, summary=$2::jsonb,
			candles_processed=$3, completed_at=NOW(), error=NULL WHERE id=$1`, id, string(rawSummary), candlesProcessed); err != nil {
			return err
		}
		for _, t := range trades {
			entryRaw, _ := json.Marshal(t.EntryCandle)
			exitRaw, _ := json.Marshal(t.ExitCandle)
			if _, err := tx.Exec(ctx, `INSERT INTO backtest_trades
				(backtest_id, seq, direction, entry_price, exit_price, entry_time, exit_time, entry_candle, exit_candle,
				 quantity, margin, notional, leverage, fees, gross_pnl, net_pnl, pnl_pct, initial_capital,
				 final_capital, exit_reason, exit_sensitivity, liquidated)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8::jsonb,$9::jsonb,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22)`,
				id, t.Seq, t.Direction, t.EntryPrice, t.ExitPrice, t.EntryTime, t.ExitTime, string(entryRaw), string(exitRaw),
				t.Quantity, t.Margin, t.Notional, t.Leverage, t.Fees, t.GrossPnL, t.NetPnL, t.PnLPct,
				t.InitialCapital, t.FinalCapital, t.ExitReason, t.ExitSensitivity, t.Liquidated); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) ListBacktests(ctx context.Context, limit, offset int) ([]domain.Backtest, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM backtests`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.pool.Query(ctx, `SELECT id, status, progress, exchange_code, symbol, timeframe,
		entry_sensitivity, exit_sensitivity, capital_mode, start_time, end_time,
		timezone, initial_capital, leverage, fee_rate, rsi_length, open_smoothing, ct_ma_length,
		COALESCE(config_snapshot,'{}'::jsonb), summary, COALESCE(error,''), candles_processed, created_at, started_at, completed_at
		FROM backtests ORDER BY created_at DESC LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []domain.Backtest
	for rows.Next() {
		bt, err := scanBacktest(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, bt)
	}
	return out, total, rows.Err()
}

func (s *Store) GetBacktest(ctx context.Context, id uuid.UUID) (domain.Backtest, error) {
	row := s.pool.QueryRow(ctx, `SELECT id, status, progress, exchange_code, symbol, timeframe,
		entry_sensitivity, exit_sensitivity, capital_mode, start_time, end_time,
		timezone, initial_capital, leverage, fee_rate, rsi_length, open_smoothing, ct_ma_length,
		COALESCE(config_snapshot,'{}'::jsonb), summary, COALESCE(error,''), candles_processed, created_at, started_at, completed_at
		FROM backtests WHERE id=$1`, id)
	return scanBacktest(row)
}

func (s *Store) ListBacktestTrades(ctx context.Context, id uuid.UUID, limit, offset int) ([]domain.BacktestTrade, int, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM backtest_trades WHERE backtest_id=$1`, id).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.pool.Query(ctx, `SELECT id, backtest_id, seq, direction, entry_price, exit_price, entry_time, exit_time,
		COALESCE(entry_candle,'null'::jsonb), COALESCE(exit_candle,'null'::jsonb), quantity, margin, notional, leverage, fees,
		gross_pnl, net_pnl, pnl_pct, initial_capital, final_capital, exit_reason, exit_sensitivity, liquidated, created_at
		FROM backtest_trades WHERE backtest_id=$1 ORDER BY seq ASC LIMIT $2 OFFSET $3`, id, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []domain.BacktestTrade
	for rows.Next() {
		var t domain.BacktestTrade
		var entryRaw, exitRaw []byte
		if err := rows.Scan(&t.ID, &t.BacktestID, &t.Seq, &t.Direction, &t.EntryPrice, &t.ExitPrice, &t.EntryTime, &t.ExitTime,
			&entryRaw, &exitRaw, &t.Quantity, &t.Margin, &t.Notional, &t.Leverage, &t.Fees, &t.GrossPnL, &t.NetPnL,
			&t.PnLPct, &t.InitialCapital, &t.FinalCapital, &t.ExitReason, &t.ExitSensitivity, &t.Liquidated, &t.CreatedAt); err != nil {
			return nil, 0, err
		}
		_ = json.Unmarshal(entryRaw, &t.EntryCandle)
		_ = json.Unmarshal(exitRaw, &t.ExitCandle)
		out = append(out, t)
	}
	return out, total, rows.Err()
}

func (s *Store) DeleteBacktest(ctx context.Context, id uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM backtests WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("backtest not found")
	}
	return nil
}

func scanBacktest(row interface{ Scan(...any) error }) (domain.Backtest, error) {
	var bt domain.Backtest
	var cfgRaw []byte
	var summaryRaw []byte
	if err := row.Scan(&bt.ID, &bt.Status, &bt.Progress, &bt.Exchange, &bt.Symbol, &bt.Timeframe,
		&bt.EntrySensitivity, &bt.ExitSensitivity, &bt.CapitalMode,
		&bt.StartTime, &bt.EndTime, &bt.Timezone, &bt.InitialCapital, &bt.Leverage, &bt.FeeRate, &bt.RSILength,
		&bt.OpenSmoothing, &bt.CTMALength, &cfgRaw, &summaryRaw, &bt.Error, &bt.CandlesProcessed,
		&bt.CreatedAt, &bt.StartedAt, &bt.CompletedAt); err != nil {
		return bt, err
	}
	_ = json.Unmarshal(cfgRaw, &bt.ConfigSnapshot)
	if len(summaryRaw) > 0 && string(summaryRaw) != "null" {
		var summary domain.BacktestSummary
		if err := json.Unmarshal(summaryRaw, &summary); err == nil {
			bt.Summary = &summary
		}
	}
	return bt, nil
}

func pgxTx(ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx) error) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	return tx.Commit(ctx)
}

// EngineSession records one application process' forward-only startup: when it
// began, when the engine became ready to evaluate market events, and the
// boundary signals may be generated from. Only the newest row is active; older
// rows are kept as an audit trail of restarts.
type EngineSession struct {
	SessionID   string         `json:"sessionId"`
	StartedAt   time.Time      `json:"startedAt"`
	ReadyAt     *time.Time     `json:"readyAt,omitempty"`
	SignalStart *time.Time     `json:"signalStartAt,omitempty"`
	Status      string         `json:"status"`
	StreamTotal int            `json:"streamTotal"`
	StreamReady int            `json:"streamReady"`
	ConfigHash  string         `json:"configHash"`
	Version     string         `json:"version"`
	Detail      map[string]any `json:"detail,omitempty"`
	UpdatedAt   time.Time      `json:"updatedAt"`
}

const engineSessionColumns = `session_id, started_at, ready_at, signal_start_at, status,
	stream_total, stream_ready, config_hash, version, COALESCE(detail,'{}'::jsonb), updated_at`

func scanEngineSession(row interface{ Scan(...any) error }) (EngineSession, error) {
	var s EngineSession
	var detail []byte
	if err := row.Scan(&s.SessionID, &s.StartedAt, &s.ReadyAt, &s.SignalStart, &s.Status,
		&s.StreamTotal, &s.StreamReady, &s.ConfigHash, &s.Version, &detail, &s.UpdatedAt); err != nil {
		return s, err
	}
	_ = json.Unmarshal(detail, &s.Detail)
	return s, nil
}

// CreateEngineSession persists a fresh session in the `initializing` state. It
// never touches previous sessions or any signal rows.
func (s *Store) CreateEngineSession(ctx context.Context, sess EngineSession) error {
	raw, err := json.Marshal(sess.Detail)
	if err != nil {
		return err
	}
	if len(raw) == 0 || string(raw) == "null" {
		raw = []byte("{}")
	}
	status := sess.Status
	if status == "" {
		status = "initializing"
	}
	_, err = s.pool.Exec(ctx, `INSERT INTO engine_sessions
		(session_id, started_at, ready_at, signal_start_at, status, stream_total, stream_ready,
		 config_hash, version, detail, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::jsonb,NOW())
		ON CONFLICT (session_id) DO UPDATE SET
			started_at=EXCLUDED.started_at, ready_at=EXCLUDED.ready_at,
			signal_start_at=EXCLUDED.signal_start_at, status=EXCLUDED.status,
			stream_total=EXCLUDED.stream_total, stream_ready=EXCLUDED.stream_ready,
			config_hash=EXCLUDED.config_hash, version=EXCLUDED.version,
			detail=EXCLUDED.detail, updated_at=NOW()`,
		sess.SessionID, sess.StartedAt, sess.ReadyAt, sess.SignalStart, status,
		sess.StreamTotal, sess.StreamReady, sess.ConfigHash, sess.Version, string(raw))
	return err
}

// UpdateEngineSession refreshes progress/readiness of an existing session.
func (s *Store) UpdateEngineSession(ctx context.Context, sess EngineSession) error {
	raw, err := json.Marshal(sess.Detail)
	if err != nil {
		return err
	}
	if len(raw) == 0 || string(raw) == "null" {
		raw = []byte("{}")
	}
	_, err = s.pool.Exec(ctx, `UPDATE engine_sessions SET
		ready_at=$2, signal_start_at=$3, status=$4, stream_total=$5, stream_ready=$6,
		config_hash=$7, version=$8, detail=$9::jsonb, updated_at=NOW()
		WHERE session_id=$1`,
		sess.SessionID, sess.ReadyAt, sess.SignalStart, sess.Status,
		sess.StreamTotal, sess.StreamReady, sess.ConfigHash, sess.Version, string(raw))
	return err
}

// LatestEngineSession returns the most recent session row.
func (s *Store) LatestEngineSession(ctx context.Context) (EngineSession, bool, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+engineSessionColumns+` FROM engine_sessions
		ORDER BY started_at DESC, updated_at DESC LIMIT 1`)
	sess, err := scanEngineSession(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return EngineSession{}, false, nil
		}
		return EngineSession{}, false, err
	}
	return sess, true, nil
}

// GetEngineSession returns one session by id.
func (s *Store) GetEngineSession(ctx context.Context, id string) (EngineSession, bool, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+engineSessionColumns+` FROM engine_sessions WHERE session_id=$1`, id)
	sess, err := scanEngineSession(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return EngineSession{}, false, nil
		}
		return EngineSession{}, false, err
	}
	return sess, true, nil
}

// ListEngineSessions returns the newest sessions first.
func (s *Store) ListEngineSessions(ctx context.Context, limit int) ([]EngineSession, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `SELECT `+engineSessionColumns+` FROM engine_sessions
		ORDER BY started_at DESC, updated_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]EngineSession, 0, limit)
	for rows.Next() {
		sess, err := scanEngineSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sess)
	}
	return out, rows.Err()
}

// LiveStateRow is one persisted live-stream state, used on startup to rebuild
// indicator state without re-running signal generation over history.
type LiveStateRow struct {
	Exchange   string
	Symbol     string
	Timeframe  string
	LastClosed *time.Time
	State      map[string]any
}

// LoadLiveStates returns every persisted live stream state.
func (s *Store) LoadLiveStates(ctx context.Context) ([]LiveStateRow, error) {
	rows, err := s.pool.Query(ctx, `SELECT exchange_code, symbol, timeframe, last_closed_time,
		COALESCE(state,'{}'::jsonb) FROM live_states`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LiveStateRow
	for rows.Next() {
		var row LiveStateRow
		var raw []byte
		if err := rows.Scan(&row.Exchange, &row.Symbol, &row.Timeframe, &row.LastClosed, &raw); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(raw, &row.State)
		out = append(out, row)
	}
	return out, rows.Err()
}

// FindOpenSignal returns the newest still-open live signal for one stream,
// ignoring signals whose configuration fingerprint no longer matches. It lets a
// restart recover an active trade instead of discarding it.
func (s *Store) FindOpenSignal(ctx context.Context, exchange, symbol, timeframe, configHash string) (domain.Signal, bool, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+signalColumns+` FROM signals
		WHERE exchange_code=$1 AND symbol=$2 AND timeframe=$3 AND config_hash=$4
			AND status IN ('EXTREME_DETECTED','WAITING_REVERSAL','WAITING_CONFIRMATION','CONFIRMED','ACTIVE')
		ORDER BY extreme_time DESC LIMIT 1`, exchange, symbol, timeframe, configHash)
	sig, err := scanSignal(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Signal{}, false, nil
		}
		return domain.Signal{}, false, err
	}
	return sig, true, nil
}
