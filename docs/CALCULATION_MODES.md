# Calculation modes

Signal supports two application-wide calculation modes. The mode is one global
setting (`dataMode` on the live configuration), persisted in the database and
applied to every stream and timeframe. It survives restarts.

| Mode | `dataMode` | Evaluates |
| --- | --- | --- |
| Candle Close (default) | `candle_close` | Confirmed, closed candles only. Behaviour is identical to 1.3.0. |
| Real-Time | `realtime` | The still-forming candle plus the latest trade price, recalculated on every tick. |

Switch it in **Settings → Strategy → Model evaluation**.

## Two data states, never mixed

Every stream keeps two separate states.

**Confirmed state** — the last closed candle and its finalized indicator values
(`ss.lastSnap`, `ss.lastCandle`). Only a candle close may advance it, and it
advances exactly once: `processClosedLocked` ignores any candle whose open time
is not newer than `ss.lastClosed`.

**Provisional state** — the currently forming candle and the indicators
recalculated from it (`ss.provSnap`, `ss.openCandle`, `ss.provPrice`).

The provisional state is **always derived from the confirmed baseline**, never
from the previous provisional result:

```
confirmed indicators ──clone──▶ advance with (forming candle, live price) ──▶ provisional values
```

Applying a tick on top of an earlier tick would compound the forming candle's
own values and the oscillator would drift upward on every tick. Because the
baseline is the confirmed state, recalculating the same tick twice produces
identical values, and `IndicatorSet.Preview` (which clones) guarantees the
confirmed state is untouched.

When a candle closes:

1. the closed candle advances the confirmed indicators (`ss.inds.Update`),
2. the signal state machine evaluates it if it qualifies for the boundary,
3. the forming candle is dropped (`ss.openCandle = nil`),
4. the next tick starts a new provisional candle from the new confirmed
   baseline.

No provisional value is ever written into the confirmed history.

## Published snapshot

`GET /live/snapshots` and the WebSocket `snapshot` envelope carry the values the
UI and the strategy both consume:

| Field | Meaning |
| --- | --- |
| `calculationMode` | Mode that produced `indicators`. |
| `provisional` | True when `indicators` came from the forming candle. |
| `calculatedAt` | When the published values were computed. |
| `indicators` | The indicator state to display (confirmed or provisional). |
| `comparison` | Authoritative price vs EMA: `price`, `ema`, `result`, `delta`, `deltaPct`, `version`. |
| `provisionalState` | The forming candle used for the calculation (real-time only). |
| `lastClosedCandle` | The confirmed candle, unchanged in both modes. |

`comparison.version` changes whenever the price or the EMA changes, so a client
can drop a frame that mixes a stale value with a fresh one.

## Strategy consumption

Both modes feed the same `algorithm.Engine`:

- **Candle-close strategies** (entry setup, reversal, confirmation, regular exit)
  always run on closed candles. Real-time mode does not open or confirm an entry
  from a forming candle — that would break the forward-only policy and make every
  intrabar wiggle a signal.
- **The intrabar rule** (Extreme Exit Sensitivity) runs on the provisional
  oscillator, which in real-time mode is the same value the panel displays.
- The entry confirmation reads the same price/EMA comparison the panel shows.

## Backtests

`POST /backtests` accepts `dataMode`. The backtester replays closed OHLCV
candles only:

- `candle_close` — **exact** fidelity, identical to the live candle-close path.
- `realtime` — accepted and labelled **approximate** in the summary
  (`fidelity: "approximate"`, with a note). A historical period has no intrabar
  ticks, so the forming candle cannot be reconstructed; the run is evaluated on
  closed candles and the UI must not present it as a real-time simulation.

## Guarantees the test suite locks in

- Provisional recalculation is idempotent and never mutates the confirmed state
  (`TestProvisionalRecalcDoesNotTouchConfirmedState`).
- The two modes cannot mix; switching back restores the confirmed values
  (`TestModesAreIsolated`).
- Candle-close mode publishes confirmed values only
  (`TestCandleCloseModePublishesConfirmedValues`).
- HARSI open/close match an independent batch implementation of the Pine source
  (`TestHARSIMatchesReferenceImplementation`).
- HARSI colour follows the HARSI open/close pair and is unaffected by the CT
  Volume direction (`TestHARSIColourIsIndependentOfCTVolume`).
