# Algorithm specification

This document describes the exact computation performed by the engine. It is the reference for the Go implementation in `backend/internal/indicators`, `backend/internal/algorithm` and `backend/internal/backtest`.

The two inputs are ports of:

- `heikin ashi rsi oscillator Source.txt`
- `ct volume indicator Source.txt`

The defaults in this project are **RSI length 10, open smoothing 5, CT MA length 30**, which override the source defaults (14, 1, 20). Every parameter is configurable at runtime.

---

## 1. Wilder RSI

For a series `x[0..n-1]` and length `L`, changes are:

```
Δ[i] = x[i] − x[i−1]            for i ≥ 1
gain[i] = max(Δ[i], 0)
loss[i] = max(−Δ[i], 0)
```

Seed (Pine `ta.rsi` behaviour — simple average of the first `L` changes):

```
avgGain = (gain[1] + … + gain[L]) / L
avgLoss = (loss[1] + … + loss[L]) / L
```

Thereafter (Wilder smoothing):

```
avgGain = (avgGain × (L − 1) + gain[i]) / L
avgLoss = (avgLoss × (L − 1) + loss[i]) / L
```

Value:

```
if avgLoss == 0 and avgGain == 0 → 50
if avgLoss == 0                 → 100
if avgGain == 0                 → 0
otherwise                       → 100 − 100 / (1 + avgGain / avgLoss)
```

The RSI becomes **ready** after `L + 1` samples. Before that, the engine treats the bar as not ready and makes no decision.

EMA (Pine `ta.ema`):

```
seed = SMA(first L values)
ema  = α·x + (1 − α)·ema_prev,   α = 2 / (L + 1)
```

SMA is a rolling mean of the last `L` values.

---

## 2. HARSI oscillator

Three independent RSIs are computed on **close**, **high** and **low**. Each is shifted by −50 so the oscillator is centred on zero:

```
closeRSI = RSI(close, L) − 50
highRSI  = RSI(high,  L) − 50
lowRSI   = RSI(low,   L) − 50
```

The Heikin-Ashi values are:

```
openRSI  = previous closeRSI        (equal to closeRSI on the first ready bar)
haClose  = (openRSI + highRSI + lowRSI + closeRSI) / 4
haHigh   = max(highRSI, max(haOpen, haClose))
haLow    = min(lowRSI,  min(haOpen, haClose))
```

`haOpen` depends on the bar index. Because Pine's `_open[smoothing]` is `na` throughout the RSI warm-up, the seed formula applies for the first `S` RSI-ready bars:

```
first S RSI-ready bars (S = open smoothing):
    haOpen = (openRSI + closeRSI) / 2

subsequent bars:
    haOpen = (prevHaOpen × S + prevHaClose) / (S + 1)
```

Colour:

```
green if haClose > haOpen
red   otherwise (including doji)
```

**Oscillator value used for extreme detection** = `haClose`. The raw `closeRSI` is exposed separately for transparency.

> The Pine source does not export the exact value used in its `plotshape` conditions; using `haClose` is the documented interpretation. Every signal stores the value that triggered it.

---

## 3. CT Volume

For a candle `(open, close, volume)`:

```
isUp          = close >= open
candleColor   = green if isUp else red

volumeMA      = SMA(volume, M)   or   EMA(volume, M)      (configurable)
volumeAboveMA = volume >= volumeMA

priceEMA      = EMA(close, M)                              (extension, see assumptions)
pricePosition = ABOVE if close > priceEMA
                BELOW if close < priceEMA
                EQUAL otherwise
```

`M = ctMaLength`. The price EMA is **not** part of the original CT Volume study; the entry rule in the specification requires a price/EMA comparison, so the platform computes an EMA of close with the same length and exposes it in the API and UI.

The CT candle colour is used only for **entry confirmation** and provisional exit alerts. Volume is displayed but does not gate entries in V1.

---

## 4. Extreme zones

Bands are configurable; defaults are `upperBand=20`, `upperExtreme=30`, `lowerBand=−20`, `lowerExtreme=−30`.

### Regular sensitivity

A setup is armed when the oscillator **enters** the band:

- **SHORT** (upper): previous value `< upperBand` **and** current value `≥ upperBand` **and** current value `≤ upperExtreme`.
- **LONG** (lower): previous value `> lowerBand` **and** current value `≤ lowerBand` **and** current value `≥ lowerExtreme`.

A jump from below the band straight through `upperExtreme` (e.g. 19 → 31) does **not** enter the band and therefore does not arm a regular setup.

### High sensitivity

A complete cross beyond the outer threshold:

- **SHORT**: previous value `≤ upperExtreme` and current value `> upperExtreme`.
- **LONG**: previous value `≥ lowerExtreme` and current value `< lowerExtreme`.

Touching exactly ±30 does not qualify.

### Exit extremes

Exit monitoring uses the **outer extreme only**, for both sensitivities:

- SHORT exits after the oscillator reaches a **negative** extreme (`≤ lowerExtreme`).
- LONG exits after the oscillator reaches a **positive** extreme (`≥ upperExtreme`).

---

## 5. State machine

```
IDLE
 └─ extreme ──────────────► EXTREME_DETECTED
                              │
                              ├─ opposite extreme ──► INVALIDATED (terminal, kept)
                              │
                              └─ HARSI colour flip ─► REVERSAL_DETECTED
                                                        │
                                                        └─ entry conditions not yet met
                                                             ─► WAITING_ENTRY_CONFIRMATION
                                                                  │
                                                                  └─ CT colour matches AND
                                                                     close beyond price EMA
                                                                     ─► ENTRY_CONFIRMED
                                                                          │
                                                                          └─► WAITING_EXIT_EXTREME
                                                                                 │
                                                                                 ├─ opposite extreme
                                                                                 │    ─► EXIT_REVERSAL_DETECTED
                                                                                 │           │
                                                                                 │           └─ HARSI colour flip
                                                                                 │              (strictly later candle)
                                                                                 │              ─► COMPLETED
                                                                                 │
                                                                                 └─ (monitoring)
```

### Direction and colour rules

| Stage | SHORT | LONG |
| --- | --- | --- |
| Extreme | upper band / upper extreme | lower band / lower extreme |
| Reversal | HARSI candle turns **green** | HARSI candle turns **red** |
| CT confirmation | CT candle **red** | CT candle **green** |
| Price confirmation | close **below** price EMA | close **above** price EMA |
| Exit extreme | oscillator reaches **negative** extreme | oscillator reaches **positive** extreme |
| Exit reversal | HARSI candle turns **red** | HARSI candle turns **green** |

### Confirmation timing

- The confirmation candle is the first **closed** candle on which both CT colour and price/EMA conditions hold **after** the reversal.
- Entry price = close of that candle. Entry time = its open time (the API timestamps are candle open times, consistently).
- The extreme, reversal and confirmation may all occur on the **same** candle; if the conditions hold, the entry is taken on that candle. The event log still records `EXTREME_DETECTED → REVERSAL_DETECTED → WAITING_ENTRY_CONFIRMATION → ENTRY_CONFIRMED`.
- The **exit reversal may not complete on the same candle as the first exit extreme**. The exit extreme is recorded, and the engine waits for the next closed candle with the correct colour.

### Invalidation

If the oscillator reaches the opposite extreme before confirmation, the setup is marked `INVALIDATED` with `invalidationReason = OPPOSITE_EXTREME_BEFORE_CONFIRMATION`. It remains queryable forever. The same candle can immediately arm a new setup in the opposite direction.

---

## 6. Events

Each transition is persisted with candle time, price, oscillator value and an optional payload:

| Event | Meaning |
| --- | --- |
| `EXTREME_DETECTED` | Setup armed |
| `REVERSAL_DETECTED` | HARSI colour flipped against the extreme |
| `WAITING_ENTRY_CONFIRMATION` | Reversal seen, confirmation not yet satisfied |
| `ENTRY_CONFIRMED` | CT + EMA confirmation satisfied, position opened |
| `EXIT_MONITORING` | Position active, watching for the opposite extreme |
| `EXIT_EXTREME_DETECTED` | Opposite extreme reached |
| `EXIT_REVERSAL_DETECTED` | Exit colour flip seen on a later candle |
| `COMPLETED` | Trade closed |
| `INVALIDATED` | Setup abandoned before entry |

Signal `status` values exposed by the API: `EXTREME_DETECTED`, `WAITING_REVERSAL`, `WAITING_CONFIRMATION`, `CONFIRMED`, `ACTIVE`, `COMPLETED`, `INVALIDATED`.

---

## 7. Position sizing and PnL

Applies identically to live snapshots and backtests:

```
margin      = current capital              (100% of capital per trade)
notional    = margin × leverage
quantity    = notional / entryPrice

LONG  gross = (exitPrice − entryPrice) × quantity
SHORT gross = (entryPrice − exitPrice) × quantity

fees        = (quantity × entryPrice + quantity × exitPrice) × feeRate
net         = gross − fees
finalCapital = capital + net
```

- Capital compounds trade by trade after fees.
- Capital is floored at zero; once wiped out, no further trades are taken.
- Backtests force-close an open position at the last available candle with `exitReason = END_OF_PERIOD`.

---

## 8. Determinism

- All decisions use **closed candles** only, in ascending close-time order.
- Backtests fetch a warm-up window before the requested range so indicators are fully seeded, but no indicator value from after a decision candle is ever used.
- Live streams recompute over a rolling window of recent closed candles; persistence is idempotent on `(exchange, symbol, timeframe, direction, extreme_time, config_hash)`.
- `configHash` is a stable fingerprint of the algorithm inputs (sensitivity, RSI length, smoothing, CT MA length/type, bands, capital, leverage, fee). Changing live parameters cannot overwrite another configuration's signals.

---

## 9. Reference tests

`backend/internal/indicators/indicators_test.go` contains a batch reference implementation of Pine's RSI and the full HARSI construction and compares it against the streaming implementation across several parameter sets (including `smoothing > rsi length`). Additional tests cover candle colour, CT volume MA and extreme-zone boundaries.

`backend/internal/algorithm/engine_test.go` walks full lifecycles: extreme → reversal → entry → exit, invalidation before confirmation, same-candle confirmation, regular band-entry semantics, high-sensitivity crosses, and event ordering.

`backend/internal/backtest/backtest_test.go` verifies sizing, fees, compounding, drawdown, capital clamping, skipped invalid prices and preservation of entry/exit timestamps.
