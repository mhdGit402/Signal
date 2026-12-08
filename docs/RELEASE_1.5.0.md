# Release 1.5.0 — Extreme exits, parallel setups, and real-time backtests

This release closes three defects reported against 1.4.0 and adds the machinery
that was missing underneath them. No strategy rule, indicator formula,
sensitivity definition or signal boundary changed; every change makes the
implementation match the rules the documentation already states.

## 1. Extreme exit sensitivity now completes the trade on the touch

### What was reported

With `exitSensitivity = extreme`, an active trade never completed when the
oscillator reached the opposite extreme. It stayed `ACTIVE` until the regular
reverted-colour candle, which is exactly what the setting exists to avoid.

### Root causes (three, all in the exit path)

1. **The intrabar rule was gated on the global setting, not on the trade.**
   The live manager ran the intrabar check only while
   `ss.exitSensitivity == extreme`. The moment an operator switched the global
   setting to `regular`, every open trade silently stopped being checked
   intrabar, even though the trade had been created under `extreme`. Fixed: the
   check now reads `Engine.EffectiveExitSensitivity(trade)`, which is the value
   captured on the trade when it was created and never re-read from live config.
2. **The touch was only recognised on the opposite side.** The comparison was
   `curr >= upperExtreme` for longs and `curr <= lowerExtreme` for shorts. Under
   `extreme` sensitivity the oscillator routinely runs *past* the extreme on the
   side the setup came from before it reverses, so the trade could sit through a
   completed move without ever touching the opposite band. Fixed: under `extreme`
   an *extreme reading* is the trigger — `|oscillator| >= exitThreshold` — while
   `regular` keeps the outer-opposite-extreme rule unchanged.
3. **`Engine.Restore` overwrote the previous-candle context with the trade's own
   extreme value.** Recovery therefore evaluated crossings against a value that
   belonged to the trade, not to the market. Fixed: the previous-candle context
   belongs to the data; recovery seeds it from the warm-up and never from the
   restored row.

### Diagnostics added

Each exit now records exactly what the rule saw: `exit_effective_sensitivity`,
`exit_detected_zone`, `exit_threshold`, `exit_observed_oscillator`,
`exit_observed_price`, `exit_trigger` (`intrabar` | `candle_close`),
`exit_calculation_mode` and `exit_event_time`
(`migrations/004_exit_diagnostics.sql`). The exit reason for a touch is
`OPPOSITE_EXTREME_TOUCHED`, so a touch is distinguishable from a candle-close
exit in history and in reports.

## 2. Parallel setup detection — an active trade no longer blocks new setups

### What was reported

An active trade suppressed detection of the opposite direction: no new setup
formed while a position was open.

### Root cause

One state machine described both things. `Engine.state` meant "where is the
setup" *and* "is a trade open"; `Process` dispatched on it and handled a single
state per event, and the setup machine was only entered from `IDLE`. An open
trade therefore made the setup path unreachable.

### The new design

Two independent lifecycles, evaluated on every market event:

* **Trade lifecycle** (`state`, `current`) — consumes exit rules only.
* **Setup lifecycle** (`setups`, one per direction) — walks the entry sequence
  and is created, advanced and confirmed regardless of the trade.

Setup state machine, persisted in the new `setups` table
(`migrations/005_setups.sql`):

```
WAITING_FOR_EXTREME → EXTREME_REACHED → WAITING_FOR_COLOR_REVERSAL
→ COLOR_REVERSAL_CONFIRMED → WAITING_FOR_EMA_CONFIRMATION → ENTRY_CONFIRMED
                     ↘ INVALIDATED / EXPIRED
```

Rules that make it deterministic and restart-safe:

* Every latched condition is written once, with its timestamp and value, and is
  never recomputed: `extreme_time/zone/value`, `reversal_time/color/value`,
  `ema_time/price/value`.
* One event is evaluated once per setup, and the setup advances as far as it can
  within that event. Conditions that all become true on the same candle confirm
  on that candle — there is no `else if` chain to stop after the first one.
* A direction that already has a developing setup is skipped when a crossing
  qualifies, so a repeated tick on the same candle cannot create duplicates.
* A setup produces **at most one** signal, recorded as `signals.setup_id`; the
  setup keeps the signal id in return. A signal created while another trade was
  open is flagged `opened_while_active` and is never dropped.
* Restart restores both: the open trade (`Engine.Restore`) and every developing
  setup (`Engine.RestoreSetup`), each continuing from its persisted state. Neither
  recovery path creates a signal or replays the events that produced one.
* Developing setups are published in the live snapshot as `developingSetups`,
  separately from `active`.

### Concurrency and state-machine notes

The engine is single-threaded per stream: the live manager holds the stream lock
while it feeds candles and ticks, so setup mutation and trade mutation are
serialised by the same lock. Setup persistence uses one upsert per setup, with
`COALESCE` on every latched column, so a partial write can never clear a latched
condition and a restart can only continue a setup, never restart it.

## 3. Real-time backtests now simulate the live rule sequence

### What was reported

All of the above was only observable live. A backtest replays closed candles, so
real-time behaviour (a trade opened mid-candle, an extreme exit fired mid-candle)
could not be exercised at scale.

### What was added

`dataMode = realtime` backtests no longer degrade to candle-close. Each closed
candle is replayed as an intrabar price path
(`open → first extreme → second extreme → close`, with the bar's own direction
deciding which extreme came first), and the provisional indicators are
recalculated at every step through `IndicatorSet.Preview` — the same call the
live manager makes on every tick — then fed to `Engine.SimulateTick`, which
applies the intrabar exit rule and closes at the observed price.

The run's summary reports `fidelity: simulated` with a note saying what is and is
not reproducible. Tick order *inside* a candle is not recorded in historical data,
so a rare sequence can still differ from live; everything else follows the same
code path as live.

This makes the reliability work testable at scale: a long period can be replayed
in seconds with the live rule order, both directions, both modes.

## 4. Warm-up sizing is one central definition

`strategy.WarmupBars(cfg)` is now the only definition, used by the live session
and the backtester alike; the default is 1000 candles (minimum 200). HARSI open is
recursive — each bar halves the influence of the seed — so a short warm-up leaves
a visible error in the first eligible candles. Warm-up candles only initialise
state: they never generate signals and never appear in Signal History.

## Files changed

Backend: `internal/algorithm/{engine.go, setup.go, setup_test.go, engine_test.go}`,
`internal/backtest/{engine.go, intrabar_test.go, simulate_test.go}`,
`internal/live/{manager.go, session.go, types.go, exit_extreme_test.go}`,
`internal/store/{signals.go, setups.go}`, `internal/domain/types.go`,
`internal/strategy/strategy.go`, `internal/indicators/indicators.go`,
`internal/config/config.go`, `internal/api/{server.go, openapi.yaml}`,
`internal/db/migrations/{004_exit_diagnostics.sql, 005_setups.sql}`.

## Tests

`go test ./...` — 10 packages green, including the new acceptance tests:

* `TestExtremeExitClosesLongOnIntrabarTouch`, `...Short...`,
  `TestRegularExitWaitsForReversal`, `TestCapturedExitSensitivitySurvivesConfigChange`,
  `TestSnapshotPublishesCompletedState`, `TestRepeatedTouchesCloseOnce`
  (`internal/live`) — both directions, both sensitivities, one completion per touch.
* `TestSetupFormsWhileTradeActive`, `TestLongSetupFormsWhileShortTradeActive`,
  `TestSetupConditionsConfirmInOneCandle`, `TestRepeatedEventsCreateOneSetup`,
  `TestSetupConfirmsOnlyOnce`, `TestSetupRestoreContinuesNotRestarts`,
  `TestSetupSignalLinksToItsSetup`, `TestSetupConfirmedWhileTradeActiveIsRecorded`,
  `TestSetupsExpireWithoutProgress` (`internal/algorithm`) — scenarios A–H.
* `TestIntrabarPathFollowsTheBarDirection`, `TestSimulateIntrabarProducesLiveStyleExits`,
  `TestSimulateIntrabarLeavesConfirmedStateUntouched` (`internal/backtest`).

## Remaining limitations

* The intrabar path of a candle is a four-step reconstruction from OHLC; the true
  tick order inside a candle is not available historically.
* A signal confirmed while another trade is open is recorded and linked to its
  setup, but only the first open trade is monitored for exit. Position sizing for
  overlapping trades is a strategy decision that has not been taken.
* Legacy rows from before the forward-only boundary keep their provenance and are
  never rewritten.
