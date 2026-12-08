# Changelog

All notable changes to Signal are documented here. Versions follow a simple
`MAJOR.MINOR.PATCH` scheme; this project is pre-1.0 semantically but uses the
version as a deployment/contract marker.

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
