# Forward-only signal generation — implementation note

This note explains how Signal guarantees that history is never turned into
signals, and where each part lives in the code.

## The problem it removes

Before 1.3.0 the stream manager fetched ~1000 historical candles on startup and
pushed all of them through `algorithm.Engine.Process`. Any setup that existed in
that window was emitted, persisted and shown as a live signal, even though no
market event had occurred while the application was running.

## The startup sequence

`internal/live/session.go` (`Startup` → `initialSync` → `initializeLocked`)
runs one fixed sequence per stream:

| Phase | What happens | Can it signal? |
| --- | --- | --- |
| `connecting` | Exchange WebSocket opens, REST adapter ready | no |
| `synchronizing` | Latest confirmed candle + current price fetched, bounded by `INITIAL_SYNC_TIMEOUT` | no |
| `initializing` | Up to `WARMUP_CANDLES` closed candles fed to `strategy.IndicatorSet` only | no |
| `ready` | Boundary drawn, session persisted, `awaitingFirstCandle` set | only events at/after the boundary |
| `failed` | Sync timed out or the stream could not initialize | no |

The warm-up loop calls `ss.inds.Update(c)` and stores the snapshot. It never
touches `ss.engine`, so the signal state machine is untouched. The engine is
only *seeded* with the last warm-up HARSI value so the first eligible candle's
crossings are well defined — the same thing the backtester does.

## The boundary

`domain.SignalBoundary` holds the session id, initialization time, signal start
time, timeframe and skew. It is created by `domain.NewSignalBoundary` as
`readyAt − SIGNAL_BOUNDARY_SKEW` (default 2 s) so exchange clock skew cannot
reclassify a candle that closed just before readiness.

* `QualifiesCandle` — true only when the candle is closed and its close time is
  at or after the boundary. The candle that was already in progress during
  startup therefore does not qualify unless it is still forming at readiness.
* `QualifiesLiveEvent` — true only for a live price event stamped at or after the
  boundary, which is how Extreme Exit Sensitivity stays forward-only.
* `FirstEligibleCandleOpen` — the first bucket that can qualify, reported to the
  UI as `firstEligibleCandleOpen`.

An engine with no boundary (backtests, replay tools) behaves exactly as before:
`entryEligible` returns true when `boundarySet` is false.

## Restart and recovery

* Indicator state is rebuilt from historical candles; it is never persisted, so
  it can never be restored inconsistently.
* `store.FindOpenSignal` finds the persisted trade for the same stream and
  config hash. `algorithm.Engine.Restore` adopts it with its lifecycle intact
  (`Restore` accepts every non-terminal status and rejects completed ones).
* Provenance is immutable. `Engine.Restore` keeps the original `SessionID` and
  `GenerationMode`, and the store writes these columns with `COALESCE`, so a
  restart can never relabel an earlier signal as new.
* A new boundary is drawn for the new session, and evaluation resumes from
  there — no signal, entry or exit is replayed or duplicated.

## Data model

`003_forward_only.sql` adds to `signals`: `session_id`, `generation_mode`,
`generated_at`, `source_event_time`, and creates `engine_sessions`
(`session_id`, `started_at`, `ready_at`, `signal_start_at`, `status`, `mode`,
`boundary_skew`, `warmup_candles`, `recovered`, `config_hash`, `version`).

Existing rows are backfilled to `generation_mode = 'legacy'` with no session, so
they are preserved, auditable, and can never be confused with forward-generated
signals. Nothing is deleted or overwritten.

## Reading history

* `scope=forward` (default) — only forward-generated rows.
* `scope=all` — everything, including pre-policy rows.
* `scope=legacy` — only pre-policy rows.
* `scope=session` + `sessionId` — one session.

`GET /signals/history` returns the counts so the UI can state what it is
showing; `GET /live/session` returns the boundary and per-stream readiness.

## Tests

| Test | Guarantee |
| --- | --- |
| `algorithm.TestBoundaryBlocksSetupFromCandleThatClosedBeforeReadiness` | a pre-boundary candle cannot open a setup |
| `algorithm.TestBoundaryAllowsSetupFromFirstCandleClosingAfterReadiness` | the first eligible candle is evaluated and stamped forward |
| `algorithm.TestBoundarySkewAbsorbsExchangeClockSkewOnly` | skew tolerance is exactly `SIGNAL_BOUNDARY_SKEW` |
| `algorithm.TestBoundaryUngatedEngineKeepsBacktestSemantics` | backtests are unchanged |
| `algorithm.TestExitAtPriceRejectsReplayedEventsBeforeBoundary` | intrabar exits are forward-only and applied once |
| `algorithm.TestRestoreAdoptsPersistedActiveTrade` | recovery adopts an active trade, refuses a completed one |
| `live.TestInitializeLockedFeedsWarmupWithoutSignals` | warm-up initializes indicators and produces zero signals |
| `live.TestProcessClosedLockedGatesSignalsOnTheBoundary` | indicator state advances, signals do not |
| `live.TestConfigurationChangeRebuildsBoundary` | re-initialization draws a new boundary without replay |
| `live.TestRecoveredTradeResumesWithoutRegenerating` | recovery does not clone or relabel the trade |
| `live.TestStreamStatusReportsBoundary` | `GET /live/session` reports a coherent boundary |
| `store.TestScopeWhereSeparatesLegacyFromForwardOnly` | legacy rows are never in the forward scope |
| `db.TestMigratePreservesExistingV1Data` | pre-existing rows survive as legacy with no session |
