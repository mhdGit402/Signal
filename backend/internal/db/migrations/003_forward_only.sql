-- Forward-only signal generation.
--
-- Every signal now records which application session produced it, the wall-clock
-- moment the engine emitted it and the market event time that triggered it.
-- Rows that predate this migration keep NULL session_id and are classified as
-- "legacy" so they are preserved but never mixed into forward-only history.
--
-- The migration runner splits statements on semicolons, so this file avoids
-- semicolons inside string literals.

ALTER TABLE signals ADD COLUMN IF NOT EXISTS session_id TEXT;
ALTER TABLE signals ADD COLUMN IF NOT EXISTS generation_mode TEXT;
ALTER TABLE signals ADD COLUMN IF NOT EXISTS generated_at TIMESTAMPTZ;
ALTER TABLE signals ADD COLUMN IF NOT EXISTS source_event_time TIMESTAMPTZ;

UPDATE signals
SET generation_mode = 'legacy'
WHERE generation_mode IS NULL;

CREATE INDEX IF NOT EXISTS idx_signals_session ON signals (session_id);
CREATE INDEX IF NOT EXISTS idx_signals_generation_mode ON signals (generation_mode, extreme_time DESC);

-- One row per application process: when the engine started, when it became
-- ready to evaluate market events, and the boundary signals may be generated
-- from. Only the most recent session is ever active.
CREATE TABLE IF NOT EXISTS engine_sessions (
    session_id TEXT PRIMARY KEY,
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    ready_at TIMESTAMPTZ,
    signal_start_at TIMESTAMPTZ,
    status TEXT NOT NULL DEFAULT 'initializing',
    stream_total INTEGER NOT NULL DEFAULT 0,
    stream_ready INTEGER NOT NULL DEFAULT 0,
    config_hash TEXT NOT NULL DEFAULT '',
    version TEXT NOT NULL DEFAULT '',
    detail JSONB NOT NULL DEFAULT '{}'::jsonb,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_engine_sessions_started ON engine_sessions (started_at DESC);
