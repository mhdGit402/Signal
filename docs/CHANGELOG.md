# Changelog

All notable changes to Signal are documented here. Versions follow a simple
`MAJOR.MINOR.PATCH` scheme; this project is pre-1.0 semantically but uses the
version as a deployment/contract marker.

## 1.5.3 — Snapshot lists are never null

- **`TypeError: Cannot read properties of null (reading 'forEach')`** in the live
  page. A stream with no signal in the 24-hour window published
  `"recentSignals": null` (a nil Go slice marshals to null), and the panel
  iterates that array to build the open-signal list. The snapshot builder now
  publishes `[]` for both `recentSignals` and `developingSetups`, and the panel
  treats both as optional so an older payload cannot break it either.
- Checked against the running stack: 18 snapshots, none with a null array.

## 1.5.2 — Setup persistence arity fix

- **`INSERT has more expressions than target columns`.** Removing the
  `COALESCE(...)` expressions from the insert column list (1.5.1) left one column
  fewer but kept 25 placeholders, so the write failed a second time with a
  different arity error. The statement is now one constant (`upsertSetupSQL`) and
  `TestUpsertSetupColumnArity` counts columns against placeholders and checks
  their numbering, so a mismatch fails in the test suite rather than in the
  database log.
- Setups were evaluated twice per event: `Process` opens them for every eligible
  direction, and `processIdle`/`processExtreme`/`processWaitingEntry` called the
  same helper again. The duplicate calls are gone.

## 1.5.1 — Setup persistence fix

- **Every setup write failed.** `setupColumns` was shared by the `SELECT` and the
  `INSERT`; it carries `COALESCE(...)` expressions, which are valid in a select
  list but not as insert column names, so PostgreSQL rejected each write with
  `syntax error at or near "("`. The failure was logged as a warning, the setup
  table stayed empty, and the developing-setups panel had nothing to show.
  Split into `setupSelectColumns` and `setupInsertColumns`.
- `005_setups.sql` — a semicolon inside a comment made the migration runner treat
  the prose after it as a statement, so the migration could not apply at all.
  Reworded the comment.

## 1.5.0 — Extreme exits, parallel setups, real-time backtests

See `docs/RELEASE_1.5.0.md` for the full report (root causes, files, tests,
limitations). Summary:

- **Extreme exit completes the trade on the touch.** The intrabar check is gated
  on the sensitivity captured on the trade, not on the live setting; an extreme
  reading on either side triggers it; recovery no longer overwrites the
  previous-candle context. Exit reason `OPPOSITE_EXTREME_TOUCHED`, plus full exit
  diagnostics (`004_exit_diagnostics.sql`).
- **An active trade no longer blocks new setups.** Trade lifecycle and setup
  lifecycle are separate; setups are persisted in `setups`
  (`005_setups.sql`) with every latched condition, confirm on the candle that
  completes them, produce at most one signal each (`signals.setup_id`), and are
  restored on restart. Developing setups are published as `developingSetups`.
- **Real-time backtests are simulated, not approximated.** Each candle is replayed
  as an intrabar path with provisional recalculation per step, using the same
  preview path as live; the summary reports `fidelity: simulated`.
- **Warm-up sizing is central** (`strategy.WarmupBars`, default 1000).

## 1.4.0 — Global calculation mode and indicator corrections

A single application-wide setting now chooses how indicators are calculated.
The existing candle-close behaviour is preserved exactly and remains the default;
a new real-time mode recalculates everything from the forming candle.

### Added

- **Global calculation mode.** `dataMode` on the live configuration takes
  `candle_close` (default) or `realtime`. It is persisted in the database, applied
  to every stream and timeframe, and survives restarts. The setting is in
  Settings → Strategy → Model evaluation.
- **Real-time provisional state.** In real-time mode the engine keeps a separate
  provisional state — the forming candle plus indicators recalculated from it —
  beside the confirmed state. The provisional values are always derived from the
  confirmed baseline (never from the previous provisional result), so repeated
  recalculation is idempotent and a candle close promotes the values exactly
  once.
- **Snapshot contract.** `LiveSnapshot` now reports `calculationMode`,
  `provisional`, `calculatedAt`, `provisionalState` and a `comparison` object
  carrying the price, the EMA, the delta and a `version` stamp, so the panel can
  never mix a stale value with a fresh price.
- **Backtest mode and fidelity.** Backtests accept `dataMode`; the run's
  summary reports `calculationMode`, `fidelity` (`exact`/`approximate`) and a
  note. A real-time run over closed candles is reported as approximate instead
  of being presented as a real-time simulation.

### Fixed

- **HARSI Open.** The open-smoothing seed was applied to the first `smoothing`
  *RSI-ready* bars; the Pine source evaluates `na(_open[i_smoothing])` against
  the **bar index**, so the seed applies to the first `smoothing` bars of the
  series. With the default RSI 10 / smoothing 5 this only changed the very first
  bars, but on short warm-ups the wrong formula stayed in force for longer and
  shifted the whole open series.
- **HARSI Open/Close verification.** A second implementation of the Pine source
  (batch, written independently) now asserts every open/high/low/close value in
  the test suite, across four parameter sets.
- **HARSI colours.** The colour is derived from the HARSI open/close pair only,
  through one shared helper; the CT Volume direction can no longer influence it.
  An exact doji is reported as `neutral` (the source paints it bearish, and the
  strategy still treats it as bearish).
- **Price vs EMA(30).** The comparison is published as one object built from the
  same snapshot the strategy consumes, using the latest market price. Previously
  the panel rendered the EMA next to a `pricePosition` computed from the last
  closed candle, so a live price move could not change it.
- **Stale forming candle.** A delayed or out-of-order kline could replace the
  forming candle and reintroduce older high/low values. The forming candle now
  only accepts the same or a newer candle and keeps the widest range observed.
- **Intrabar rules switched off silently.** When no kline arrived for twice the
  timeframe the forming candle became `nil`, which silently disabled the
  intrabar extreme-exit rule. The candle is now repaired against the clock and
  seeded from the last known price, so intrabar evaluation keeps running.

### Changed

- Exit-reversal colour checks go through shared bullish/bearish helpers, so the
  added `neutral` colour behaves exactly like the source's bearish candle and the
  strategy keeps two states, not three.
- API version `1.4.0`; OpenAPI updated with `dataMode`, `PriceComparison` and the
  new snapshot fields.

### Tests

- New: independent HARSI reference implementation, open-seed semantics, colour
  independence from CT Volume, neutral/doji strategy behaviour, provisional
  recalculation idempotence, mode isolation, confirmed-state immutability and the
  snapshot contract.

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
