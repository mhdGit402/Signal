# Changelog

All notable changes to Signal are documented here. Versions follow a simple
`MAJOR.MINOR.PATCH` scheme; this project is pre-1.0 semantically but uses the
version as a deployment/contract marker.

## 1.3.0 — Forward-only signal generation

Startup no longer replays history through the strategy. Historical candles are
used only to warm the indicators; signals are generated exclusively from market
events that occur after an explicit, persisted boundary. Existing signal rows
are preserved.

### Added

- **Explicit signal-generation boundary.** After the initial market sync and
  indicator warm-up succeed, the engine stores an application session id, the
  engine initialization timestamp, the signal-generation start timestamp, the
  last processed candle per symbol and timeframe, and readiness status in the
  new `engine_sessions` table. `GET /live/session` reports it, including the
  first eligible candle for each stream.
- **Warm-up without signals.** Up to `WARMUP_CANDLES` (default 600) closed
  candles initialize RSI, Heikin Ashi, moving averages, CT Volume and other
  rolling state. They never enter the signal state machine, so a restart cannot
  fabricate historical setups.
- **Candle-close gating.** A closed candle is only evaluated when its close time
  is at or after the boundary (minus `SIGNAL_BOUNDARY_SKEW`, default `2s`, to
  absorb exchange clock skew). The candle that was already in progress during
  startup is not signalled unless it is still forming at readiness.
- **Intrabar gating.** Live price events (Extreme Exit Sensitivity) are only
  considered after the boundary, and each event applies at most once.
- **Restart recovery.** On restart the engine rebuilds indicator state from
  history, adopts the persisted open trade with `algorithm.Engine.Restore`, and
  resumes evaluation from a new boundary. No signal, entry or exit is
  duplicated, and an active trade is never discarded.
- **Signal provenance.** `signals` gained `session_id`, `generation_mode`
  (`forward`/`legacy`), `generated_at` and `source_event_time`, written once and
  never relabelled by later runs.
- **History scopes.** `GET /signals` and `GET /signals/summary` accept
  `scope=forward|all|legacy|session` plus `sessionId`. `forward` is the default,
  so the Signal History page shows only genuinely generated signals;
  `GET /signals/history` returns the composition counts and recent sessions.
- **UI**: a forward-only banner and scope selector on Signal History, an origin
  column distinguishing forward rows from pre-policy rows, a session badge on
  Live Signals, and a Forward-only card plus per-stream readiness on Settings.

### Changed

- The stream manager initializes each stream in a defined order (sync →
  warm-up → boundary → ready → evaluate) and reports the phase per stream.
- `Signal History` subtitles and empty states describe forward-only semantics.

### Migration

`backend/internal/db/migrations/003_forward_only.sql` runs automatically on
start. It is idempotent:

- Adds `session_id`, `generation_mode`, `generated_at` and `source_event_time`
  to `signals`, backfills `generation_mode = 'legacy'` for existing rows and
  leaves their `session_id` empty, so they can never be mistaken for
  forward-generated signals.
- Creates `engine_sessions` with indexes on start time and status.
- Deletes and overwrites nothing. Pre-policy rows remain visible through
  `scope=legacy` and `scope=all`.

### Compatibility

- The REST API remains under `/api/v1`.
- Callers that do not pass `scope` now receive forward-only rows by default.
  Pass `scope=all` to reproduce the previous behaviour.
- Backtests are unaffected: an engine without a boundary behaves exactly as
  before.

## 1.2.0 — Zero-day update

An in-place upgrade of the V1 platform. Existing databases and signals are
preserved; see **Migration** below.

### Added

- **Continuous exchange WebSockets** for Binance, Bybit and OKX with reconnect
  and exponential backoff, heartbeat handling and REST gap recovery.
- **Authoritative market store** (`MarketStore`): one latest-price row per
  exchange+symbol, monotonic sequencing, rejection of older/duplicate
  timestamps, staleness detection and persistence/recovery across restarts.
  Exposed through `GET /live/markets`.
- **Application-wide manual refresh** (`POST /live/refresh`): one backend cycle
  validates prices, recalculates price-dependent values, updates the engine,
  persists state and returns one coherent snapshot set. Concurrent callers share
  the in-flight cycle; every stream carries the same `updateId`, broadcast as a
  `refresh` WebSocket envelope.
- **Separate entry and exit sensitivity.** Entry is `regular` (band entry) or
  `high` (cross beyond). Exit is `regular` (reverted-colour closed candle) or
  `extreme` (first opposite-extreme touch). They are independent, stored per
  signal and per backtest trade, and included in the config fingerprint.
- **Real-time extreme-exit evaluation.** The live engine previews the forming
  candle with the latest canonical price and records an extreme exit exactly
  once (`ExitAtPrice`). Regular exits remain closed-candle only.
- **Backtest capital modes**: `compound` (shared pool, compounds, stops on
  liquidation/exhaustion) and `independent` (fixed initial capital per trade,
  continues after losers). Persisted per run and per trade.
- **Filtered signal-history summary** (`GET /signals/summary`) using exactly the
  same predicate as `/signals`; open setups are excluded from completed-trade
  metrics.
- **Signal-history symbol filter from the trading-pair registry**, with
  validation and a legacy `sensitivity` query alias for entry sensitivity.
- **Responsive layout**: fixed desktop sidebar, mobile bottom navigation, safe
  area handling and accessible controls.
- **Local/UTC time display toggle**, persisted in `localStorage` and applied at
  render time only.
- **Favicon** assets matching the in-app logo.
- **Canonical price vs. confirmed candle** are now distinct fields throughout
  the API, snapshots and UI.
- **Exit audit fields**: `exitReason`, `exitSensitivity` and `liquidated` on
  signals/trades.

### Changed

- Config field `sensitivity` is now `entrySensitivity`; `exitSensitivity` is
  new. The old query parameter is still accepted as a deprecated alias.
- Snapshots expose `market`, `marketStale`, `updateId`, `lastClosedCandle` and
  `openCandle` separately.
- Backtest results expose `capitalMode`, `liquidatedTrades` and
  `terminatedEarly`.
- Version bumped to **1.2.0** across the backend, OpenAPI contract, frontend
  package and UI.

### Migration

`backend/internal/db/migrations/002_zero_day.sql` runs automatically on start:

- Renames `sensitivity` → `entry_sensitivity` on `algorithm_configs`, `signals`
  and `backtests`.
- Adds `exit_sensitivity` (default `regular`) to those tables and
  `backtest_trades`.
- Adds `capital_mode` (default `compound`) to `backtests`, `exit_reason` to
  `signals`, and `liquidated` to `backtest_trades`.
- Creates the `market_prices` table and sensitivity indexes.
- Normalises the default backtest preset JSON to the new field names.

The migration is idempotent and preserves existing V1 rows. Integration tests
(`TestMigrateIsIdempotent`, `TestMigratePreservesExistingV1Data`) run when
`TEST_DATABASE_URL` points at a throwaway Postgres instance.

### Compatibility

- The REST API remains under `/api/v1`.
- `GET /signals?sensitivity=...` continues to work as an alias for
  `entrySensitivity`.
- Stored timestamps remain UTC; the new display toggle does not affect data.
- Live behaviour is unchanged for existing `regular`/`regular` configurations.
