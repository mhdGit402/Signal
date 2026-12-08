-- Zero-day update: separate entry/exit sensitivity, backtest capital modes,
-- authoritative real-time market prices and exit audit fields.
--
-- The migration runner splits statements on semicolons, so this file avoids
-- semicolons inside string literals.

ALTER TABLE algorithm_configs RENAME COLUMN sensitivity TO entry_sensitivity;
ALTER TABLE algorithm_configs ADD COLUMN IF NOT EXISTS exit_sensitivity TEXT NOT NULL DEFAULT 'regular';

ALTER TABLE signals RENAME COLUMN sensitivity TO entry_sensitivity;
ALTER TABLE signals ADD COLUMN IF NOT EXISTS exit_sensitivity TEXT NOT NULL DEFAULT 'regular';
ALTER TABLE signals ADD COLUMN IF NOT EXISTS exit_reason TEXT;

ALTER TABLE backtests RENAME COLUMN sensitivity TO entry_sensitivity;
ALTER TABLE backtests ADD COLUMN IF NOT EXISTS exit_sensitivity TEXT NOT NULL DEFAULT 'regular';
ALTER TABLE backtests ADD COLUMN IF NOT EXISTS capital_mode TEXT NOT NULL DEFAULT 'compound';

ALTER TABLE backtest_trades ADD COLUMN IF NOT EXISTS exit_sensitivity TEXT NOT NULL DEFAULT 'regular';
ALTER TABLE backtest_trades ADD COLUMN IF NOT EXISTS liquidated BOOLEAN NOT NULL DEFAULT FALSE;

CREATE INDEX IF NOT EXISTS idx_signals_entry_sensitivity ON signals (entry_sensitivity, extreme_time DESC);
CREATE INDEX IF NOT EXISTS idx_signals_exit_sensitivity ON signals (exit_sensitivity, extreme_time DESC);

CREATE TABLE IF NOT EXISTS market_prices (
    exchange_code TEXT NOT NULL,
    symbol TEXT NOT NULL,
    price DOUBLE PRECISION NOT NULL DEFAULT 0,
    change_24h_pct DOUBLE PRECISION NOT NULL DEFAULT 0,
    high_24h DOUBLE PRECISION NOT NULL DEFAULT 0,
    low_24h DOUBLE PRECISION NOT NULL DEFAULT 0,
    volume_24h DOUBLE PRECISION NOT NULL DEFAULT 0,
    market_time TIMESTAMPTZ,
    source TEXT NOT NULL DEFAULT 'rest',
    sequence BIGINT NOT NULL DEFAULT 0,
    connected BOOLEAN NOT NULL DEFAULT FALSE,
    connection_status TEXT NOT NULL DEFAULT 'connecting',
    last_event_at TIMESTAMPTZ,
    update_id TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (exchange_code, symbol)
);

-- Normalise the default backtest preset to the new field names.
UPDATE backtest_configs
SET config = (config - 'sensitivity') || jsonb_build_object(
    'entrySensitivity', COALESCE(config->>'sensitivity', 'regular'),
    'exitSensitivity', COALESCE(config->>'exitSensitivity', 'regular'),
    'capitalMode', COALESCE(config->>'capitalMode', 'compound')
)
WHERE config ? 'sensitivity';
