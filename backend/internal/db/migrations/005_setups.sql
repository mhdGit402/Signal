-- 005_setups.sql
--
-- Persistent setup state machine.
--
-- A setup is a detection in progress. It is deliberately separate from a signal:
-- before this table, "a setup is forming" and "a trade is open" were the same
-- state, so an open trade silently blocked every new setup. With setups stored on
-- their own, an active trade never stops the opposite direction from being
-- detected, and a restart continues a developing setup instead of forgetting it.
--
-- All columns are additive; no existing row is modified.

CREATE TABLE IF NOT EXISTS setups (
	id UUID PRIMARY KEY,
	exchange TEXT NOT NULL,
	symbol TEXT NOT NULL,
	timeframe TEXT NOT NULL,
	direction TEXT NOT NULL,
	state TEXT NOT NULL,
	entry_sensitivity TEXT,
	exit_sensitivity TEXT,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	-- Latched conditions. Each timestamp/value pair is written once, when the
	-- condition first becomes true, and is never recomputed.
	extreme_time TIMESTAMPTZ,
	extreme_zone TEXT,
	extreme_value DOUBLE PRECISION,
	reversal_time TIMESTAMPTZ,
	reversal_color TEXT,
	reversal_value DOUBLE PRECISION,
	ema_time TIMESTAMPTZ,
	ema_price DOUBLE PRECISION,
	ema_value DOUBLE PRECISION,
	calculation_mode TEXT,
	-- The signal this setup produced. At most one signal per setup.
	signal_id UUID,
	invalidation_reason TEXT,
	source_event_time TIMESTAMPTZ,
	session_id TEXT
);

-- Developing setups are read on every restart; terminal ones are history.
CREATE INDEX IF NOT EXISTS idx_setups_open ON setups (exchange, symbol, timeframe, state);
CREATE INDEX IF NOT EXISTS idx_setups_signal ON setups (signal_id);

-- The signal keeps a link back to the setup that produced it.
ALTER TABLE signals
	ADD COLUMN IF NOT EXISTS setup_id UUID,
	ADD COLUMN IF NOT EXISTS opened_while_active BOOLEAN NOT NULL DEFAULT FALSE;

CREATE INDEX IF NOT EXISTS idx_signals_setup ON signals (setup_id);
