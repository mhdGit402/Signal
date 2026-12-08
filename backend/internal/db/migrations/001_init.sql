-- Signal Platform V1 schema.
-- All timestamps are stored in UTC (timestamptz).

CREATE TABLE IF NOT EXISTS exchanges (
    id UUID PRIMARY KEY,
    code TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS trading_pairs (
    id UUID PRIMARY KEY,
    symbol TEXT NOT NULL UNIQUE,
    base_asset TEXT NOT NULL,
    quote_asset TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS algorithm_configs (
    id UUID PRIMARY KEY,
    scope TEXT NOT NULL DEFAULT 'live',
    exchange_code TEXT NOT NULL DEFAULT 'binance',
    symbol TEXT NOT NULL DEFAULT 'BTCUSDT',
    timeframes TEXT[] NOT NULL DEFAULT ARRAY['1m','5m','15m'],
    sensitivity TEXT NOT NULL DEFAULT 'regular',
    rsi_length INTEGER NOT NULL DEFAULT 10,
    open_smoothing INTEGER NOT NULL DEFAULT 5,
    ct_ma_length INTEGER NOT NULL DEFAULT 30,
    ct_ma_type TEXT NOT NULL DEFAULT 'SMA',
    data_mode TEXT NOT NULL DEFAULT 'candle_close',
    upper_band DOUBLE PRECISION NOT NULL DEFAULT 20,
    upper_extreme DOUBLE PRECISION NOT NULL DEFAULT 30,
    lower_band DOUBLE PRECISION NOT NULL DEFAULT -20,
    lower_extreme DOUBLE PRECISION NOT NULL DEFAULT -30,
    capital DOUBLE PRECISION NOT NULL DEFAULT 10000,
    leverage DOUBLE PRECISION NOT NULL DEFAULT 1,
    fee_rate DOUBLE PRECISION NOT NULL DEFAULT 0.001,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT algorithm_configs_scope_check CHECK (scope = 'live')
);

CREATE TABLE IF NOT EXISTS backtest_configs (
    id UUID PRIMARY KEY,
    name TEXT NOT NULL,
    is_default BOOLEAN NOT NULL DEFAULT TRUE,
    config JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS signals (
    id UUID PRIMARY KEY,
    exchange_code TEXT NOT NULL,
    symbol TEXT NOT NULL,
    timeframe TEXT NOT NULL,
    sensitivity TEXT NOT NULL,
    direction TEXT NOT NULL,
    status TEXT NOT NULL,
    state TEXT NOT NULL,
    extreme_zone TEXT NOT NULL,
    extreme_value DOUBLE PRECISION NOT NULL DEFAULT 0,
    extreme_time TIMESTAMPTZ NOT NULL,
    extreme_candle JSONB,
    reversal_time TIMESTAMPTZ,
    reversal_value DOUBLE PRECISION,
    reversal_candle JSONB,
    entry_time TIMESTAMPTZ,
    entry_price DOUBLE PRECISION,
    entry_candle JSONB,
    exit_extreme_time TIMESTAMPTZ,
    exit_extreme_value DOUBLE PRECISION,
    exit_reversal_time TIMESTAMPTZ,
    exit_time TIMESTAMPTZ,
    exit_price DOUBLE PRECISION,
    exit_candle JSONB,
    invalidation_reason TEXT,
    last_price DOUBLE PRECISION,
    unrealized_pnl DOUBLE PRECISION NOT NULL DEFAULT 0,
    realized_pnl DOUBLE PRECISION,
    pnl_pct DOUBLE PRECISION,
    quantity DOUBLE PRECISION,
    margin DOUBLE PRECISION,
    leverage DOUBLE PRECISION NOT NULL DEFAULT 1,
    fees DOUBLE PRECISION,
    capital DOUBLE PRECISION NOT NULL DEFAULT 10000,
    rsi_length INTEGER NOT NULL,
    open_smoothing INTEGER NOT NULL,
    ct_ma_length INTEGER NOT NULL,
    upper_band DOUBLE PRECISION NOT NULL,
    upper_extreme DOUBLE PRECISION NOT NULL,
    lower_band DOUBLE PRECISION NOT NULL,
    lower_extreme DOUBLE PRECISION NOT NULL,
    config_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
    config_hash TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT signals_unique_setup UNIQUE (exchange_code, symbol, timeframe, direction, extreme_time, config_hash)
);

CREATE INDEX IF NOT EXISTS idx_signals_lookup ON signals (exchange_code, symbol, timeframe, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_signals_status ON signals (status, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_signals_extreme_time ON signals (extreme_time DESC);

CREATE TABLE IF NOT EXISTS signal_events (
    id BIGSERIAL PRIMARY KEY,
    signal_id UUID NOT NULL REFERENCES signals(id) ON DELETE CASCADE,
    event_type TEXT NOT NULL,
    from_state TEXT,
    to_state TEXT,
    candle_time TIMESTAMPTZ NOT NULL,
    price DOUBLE PRECISION,
    oscillator_value DOUBLE PRECISION,
    message TEXT,
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT signal_events_unique UNIQUE (signal_id, event_type, candle_time)
);

CREATE INDEX IF NOT EXISTS idx_signal_events_signal ON signal_events (signal_id, candle_time ASC);

CREATE TABLE IF NOT EXISTS backtests (
    id UUID PRIMARY KEY,
    status TEXT NOT NULL DEFAULT 'pending',
    progress INTEGER NOT NULL DEFAULT 0,
    exchange_code TEXT NOT NULL,
    symbol TEXT NOT NULL,
    timeframe TEXT NOT NULL,
    sensitivity TEXT NOT NULL,
    start_time TIMESTAMPTZ NOT NULL,
    end_time TIMESTAMPTZ NOT NULL,
    timezone TEXT NOT NULL DEFAULT 'UTC',
    initial_capital DOUBLE PRECISION NOT NULL,
    leverage DOUBLE PRECISION NOT NULL,
    fee_rate DOUBLE PRECISION NOT NULL,
    rsi_length INTEGER NOT NULL,
    open_smoothing INTEGER NOT NULL,
    ct_ma_length INTEGER NOT NULL,
    config_snapshot JSONB NOT NULL,
    summary JSONB,
    error TEXT,
    candles_processed INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_backtests_created ON backtests (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_backtests_status ON backtests (status);

CREATE TABLE IF NOT EXISTS backtest_trades (
    id BIGSERIAL PRIMARY KEY,
    backtest_id UUID NOT NULL REFERENCES backtests(id) ON DELETE CASCADE,
    seq INTEGER NOT NULL,
    direction TEXT NOT NULL,
    entry_price DOUBLE PRECISION NOT NULL,
    exit_price DOUBLE PRECISION NOT NULL,
    entry_time TIMESTAMPTZ NOT NULL,
    exit_time TIMESTAMPTZ NOT NULL,
    entry_candle JSONB,
    exit_candle JSONB,
    quantity DOUBLE PRECISION NOT NULL,
    margin DOUBLE PRECISION NOT NULL,
    notional DOUBLE PRECISION NOT NULL,
    leverage DOUBLE PRECISION NOT NULL,
    fees DOUBLE PRECISION NOT NULL,
    gross_pnl DOUBLE PRECISION NOT NULL,
    net_pnl DOUBLE PRECISION NOT NULL,
    pnl_pct DOUBLE PRECISION NOT NULL,
    initial_capital DOUBLE PRECISION NOT NULL,
    final_capital DOUBLE PRECISION NOT NULL,
    exit_reason TEXT NOT NULL DEFAULT 'EXIT_SIGNAL',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT backtest_trades_unique_seq UNIQUE (backtest_id, seq)
);

CREATE INDEX IF NOT EXISTS idx_backtest_trades_backtest ON backtest_trades (backtest_id, seq);

CREATE TABLE IF NOT EXISTS candles (
    id BIGSERIAL PRIMARY KEY,
    exchange_code TEXT NOT NULL,
    symbol TEXT NOT NULL,
    timeframe TEXT NOT NULL,
    open_time TIMESTAMPTZ NOT NULL,
    close_time TIMESTAMPTZ NOT NULL,
    open DOUBLE PRECISION NOT NULL,
    high DOUBLE PRECISION NOT NULL,
    low DOUBLE PRECISION NOT NULL,
    close DOUBLE PRECISION NOT NULL,
    volume DOUBLE PRECISION NOT NULL,
    closed BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT candles_unique UNIQUE (exchange_code, symbol, timeframe, open_time)
);

CREATE INDEX IF NOT EXISTS idx_candles_lookup ON candles (exchange_code, symbol, timeframe, open_time DESC);

CREATE TABLE IF NOT EXISTS live_states (
    exchange_code TEXT NOT NULL,
    symbol TEXT NOT NULL,
    timeframe TEXT NOT NULL,
    last_closed_time TIMESTAMPTZ,
    state JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (exchange_code, symbol, timeframe)
);

-- Seed exchange + pair catalog. UUIDs are stable so restarts are idempotent.
INSERT INTO exchanges (id, code, name, enabled) VALUES
    ('11111111-1111-1111-1111-111111111111', 'binance', 'Binance', TRUE),
    ('22222222-2222-2222-2222-222222222222', 'bybit', 'Bybit', TRUE),
    ('33333333-3333-3333-3333-333333333333', 'okx', 'OKX', TRUE)
ON CONFLICT (code) DO NOTHING;

INSERT INTO trading_pairs (id, symbol, base_asset, quote_asset, enabled) VALUES
    ('aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa', 'BTCUSDT', 'BTC', 'USDT', TRUE),
    ('bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb', 'SOLUSDT', 'SOL', 'USDT', TRUE)
ON CONFLICT (symbol) DO NOTHING;

-- Default live configuration (independent from backtest configuration).
INSERT INTO algorithm_configs (id, scope) VALUES
    ('cccccccc-cccc-cccc-cccc-cccccccccccc', 'live')
ON CONFLICT (id) DO NOTHING;

-- Default backtest configuration preset.
INSERT INTO backtest_configs (id, name, is_default, config) VALUES
    ('dddddddd-dddd-dddd-dddd-dddddddddddd', 'Default Backtest', TRUE, '{
        "initialCapital": 10000,
        "symbol": "BTCUSDT",
        "exchange": "binance",
        "sensitivity": "regular",
        "timeframe": "1m",
        "leverage": 1,
        "feeRate": 0.001,
        "ctMaLength": 30,
        "rsiLength": 10,
        "openSmoothing": 5,
        "timezone": "UTC"
    }'::jsonb)
ON CONFLICT (id) DO NOTHING;
