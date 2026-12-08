-- 004_exit_diagnostics.sql
--
-- Records, per signal, exactly what the exit rule saw when it fired. These
-- columns make it possible to tell a detection failure (the rule never fired)
-- apart from a persistence failure (the rule fired but the row was not updated)
-- or a UI failure (the row is right but the screen showed stale data).
--
-- All columns are additive and nullable, so existing rows are preserved as-is.

ALTER TABLE signals
	-- The sensitivity the exit actually used. Captured when the trade is created
	-- so changing the global setting never rewrites an open trade's rules.
	ADD COLUMN IF NOT EXISTS exit_effective_sensitivity TEXT,
	-- The oscillator zone that armed the exit, and the threshold compared against.
	ADD COLUMN IF NOT EXISTS exit_detected_zone TEXT,
	ADD COLUMN IF NOT EXISTS exit_threshold DOUBLE PRECISION,
	-- The values the rule observed when it fired.
	ADD COLUMN IF NOT EXISTS exit_observed_oscillator DOUBLE PRECISION,
	ADD COLUMN IF NOT EXISTS exit_observed_price DOUBLE PRECISION,
	-- "intrabar" (live price event) or "candle_close" (confirmed candle).
	ADD COLUMN IF NOT EXISTS exit_trigger TEXT,
	-- The calculation mode the exit was evaluated under.
	ADD COLUMN IF NOT EXISTS exit_calculation_mode TEXT,
	-- The market-data event time of the triggering event.
	ADD COLUMN IF NOT EXISTS exit_event_time TIMESTAMPTZ;

-- Backfill the captured sensitivity for rows created before this migration so
-- every trade reports the sensitivity it was actually created with.
UPDATE signals
SET exit_effective_sensitivity = exit_sensitivity
WHERE exit_effective_sensitivity IS NULL
	AND exit_sensitivity IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_signals_exit_trigger ON signals (exit_trigger);
