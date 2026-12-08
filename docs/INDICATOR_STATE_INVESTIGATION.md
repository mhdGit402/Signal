# Diagnostic report — Indicator State calculation and update mechanism

**Status: investigation only. No code, schema, calculation or UI change was made.**

Everything below is read from the current working tree (post-1.3.0 forward-only
work, nothing committed). Line references are to that tree.

---

## 0. Answer in one paragraph

The Indicator State panel is **not** stale because of a cache or a slow poll. It
is stale **by construction**: every value on the panel is computed from the last
*closed* candle, while the engine's only intrabar rule (Extreme Exit) silently
computes a *different*, hidden oscillator from the forming candle plus the last
trade price. The panel therefore shows confirmed-candle values that cannot move
between candle closes, and the engine evaluates intrabar conditions against a
preview the user never sees. On top of that, the intrabar preview's price input
is the exchange *candle close*, not the trade price, and its time gate can
suppress an exit that the market has already met. Those three findings explain
the reported "exit met in the market but not recognised" symptom far better than
a stale-data hypothesis.

---

## 1. Every displayed parameter

The panel is `frontend/src/components/IndicatorPanel.tsx`. It renders one object,
`Snapshot.Indicators` (`live.IndicatorSnapshot`,
`backend/internal/live/types.go:9`), built once per snapshot in
`buildIndicatorSnapshot` (`backend/internal/live/manager.go:1223`).

| # | Parameter (UI) | JSON field | Backend source | Formula | Inputs | Uses latest price? | Update trigger | Storage | UI refresh |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | HARSI candle colour | `harsiColor` | `indicators.HARSI.Update` (`indicators.go:211`) | `close > open ? green : red` on the **Heikin-Ashi-of-RSI** candle | `high, low, close` of one candle | no | candle close | in-memory `HARSI.last` | snapshot envelope |
| 2 | HARSI open | `harsiOpen` | same | `(prevOpen·s + prevClose)/(s+1)` after `s` ready bars, else `(openRsi+closeRsi)/2` | same | no | candle close | same | same |
| 3 | HARSI close (oscillator) | `harsiClose` / `oscillator` | same | `(openRsi + zHigh + zLow + zClose)/4` where `zX = RSI(X) − 50` | same | no | candle close | same | same |
| 4 | HARSI zero-median RSI | `harsiRsi` | same | `RSI(close) − 50` | close series | no | candle close | same | same |
| 5 | Raw RSI | `harsiRawRsi` | same | Wilder RSI(close, `RSILength`) | close series | no | candle close | same | same |
| 6 | Extreme zone badge | `extremeZone` | `indicators.ExtremeZone` (`indicators.go:392`) | band classification of `harsiClose` against ±20 / ±30 | `harsiClose`, live config | no | candle close | same | same |
| 7 | CT candle colour | `ctColor` | `indicators.CTVolume.Update` (`indicators.go:317`) | `close >= open ? green : red` | open/close of one candle | no | candle close | in-memory `CTVolume.last` | same |
| 8 | CT volume | `ctVolume` | same | the candle's `volume` | candle volume | no | candle close | same | same |
| 9 | CT volume MA | `ctVolumeMa` | same | `SMA`/`EMA(volume, CTMALength)` | volume series | no | candle close | same | same |
| 10 | MA ready flag | `ctMaReady` | same | warm-up complete | volume series | no | candle close | same | same |
| 11 | Volume above MA | `volumeAboveMa` | same | `volume >= ma` | volume + ma | no | candle close | same | same |
| 12 | Price vs EMA — value | `priceEma` | same (`CTVolume.priceEMA`) | `EMA(close, CTMALength)`, seeded with an SMA of the first `length` closes (`indicators.go:103`) | **close series**, never the trade price | **no** | candle close | same | same |
| 13 | Price vs EMA — readiness | `priceEMAReady` | same | warm-up complete | close series | no | candle close | same | same |
| 14 | Price vs EMA — position | `pricePosition` | same | `close > ema ? ABOVE : close < ema ? BELOW : EQUAL` | candle close + ema | **no** (uses the candle close, not `market.Price`) | candle close | same | same |

### Where the values are stored

* **In memory only** — `streamRuntime.lastSnap` (`strategy.Snapshot`,
  `live/manager.go:44` area), written by `processClosedLocked` →
  `ss.inds.Update(candle)` (`live/manager.go:704`) and by warm-up
  (`live/session.go:309-316`). Nothing about indicator state is persisted, so a
  restart rebuilds it from history (that part is correct and deliberate).
* **Database** — the *candles* (`store.UpsertCandles`) and the *signals*, not the
  indicator values.
* **No cache layer** between calculation and consumption: `evaluateLocked`
  (`manager.go:729`) reads `ss.lastSnap` directly, so the algorithm and the UI
  read the same struct — they are **not** reading two different sources.

### How often the UI receives a value

* The panel is fed by `Snapshot` envelopes published by `evaluateLocked`.
  Publication is throttled to **750 ms** (`manager.go`, `publish := force ||
  critical || now.Sub(ss.lastPublish) >= 750*time.Millisecond`).
* `evaluateLocked` is called from three places: on every accepted trade price
  (`handleMarketEvent` → `evaluateSymbol`, `manager.go:342-368`), on every kline
  event, and once per `doRunStream` cycle (`pollEvery`: 1m → ≥3 s, 5m → ≥6 s,
  15m → ≥12 s).
* `GET /live/snapshots` (`handlers_backtests.go:83`) returns `ss.snapshot`, i.e.
  the last *published* snapshot — so a page load can be up to 750 ms plus one
  price event behind, never more.

So: the transport is fine, the throttle is fine. **The panel refreshes on time;
the numbers inside it do not change, because their inputs only change on candle
close.**

---

## 2. Complete data flow, traced

```
Exchange WS (binance/bybit/okx)
  └─ exchange.Stream → MarketEvent{Kind:"price"} | {Kind:"kline"}
       (stream_exchanges.go:48/88, 156/188, 252/275)
        ↓  live/manager.go runWorker → handleMarketEvent (line 342)
   ┌────┴─────────────────────────────────────────────┐
   │ "price": market.ApplyPrice (live/market.go:46)   │  ← monotonic event-time guard,
   │          → evaluateSymbol → evaluateLocked        │    equal-time+equal-price ignored
   │ "kline": market.ApplyPrice(price=k.Close)        │  ← ★ candle close used as a price
   │          if Closed → applyClosedCandle           │
   │              → processClosedLocked:              │
   │                  inds.Update(candle)  (state)    │  ← ★ only place confirmed state moves
   │                  if boundary.QualifiesCandle:    │
   │                      engine.Process(input)       │
   │          else     → updateOpenCandle             │
   │          → evaluateSymbol → evaluateLocked       │
   └──────────────────────────────────────────────────┘
        ↓
   evaluateLocked (manager.go:729)
     • Extreme-exit intrabar preview:  ss.inds.Preview(openCandle+price)
                                       → engine.ExitAtPrice  (lines 748-772)
     • unrealised PnL from market.Price
     • indicators := buildIndicatorSnapshot(ss.lastSnap)   ← ★ confirmed state only
     • publish "snapshot" (≤ every 750 ms) + "exit_pending"
        ↓
   ws.Hub.Publish (internal/ws) → browser
        ↓
   useSignalSocket (frontend/src/hooks/useSignalSocket.ts:27)
        ↓
   LivePage mergeSnapshots (LivePage.tsx:76, only accepts newer `updatedAt`)
        ↓
   IndicatorPanel (IndicatorPanel.tsx:14)
```

### Where updates stop or diverge — five distinct places

| # | Location | What happens | Consequence |
| --- | --- | --- | --- |
| A | `buildIndicatorSnapshot(ss.lastSnap)` (`manager.go:1223` call at 848) | the panel is built from confirmed-candle state only | nothing on the panel can react to a price tick — by design, but undocumented in the UI |
| B | `ss.inds.Preview(cc)` (`manager.go:754`) | the intrabar oscillator used by the exit rule is computed and **thrown away** | the engine's exit number and the panel's number are different numbers; the user can never verify the exit |
| C | `updateOpenCandle` (`manager.go:370`) | stores the WS kline candle; its `Close` is the last kline close, and it is only refreshed by kline events | the intrabar preview can use an older price than `market.Price` (see issue 4) |
| D | `currentOpenCandle` (`manager.go:903`) | returns `nil` when `now − openTime > 2 × timeframe` | after a missed kline the intrabar rule silently stops evaluating (see issue 5) |
| E | `handleMarketEvent` "kline" branch (`manager.go:352`) | `market.ApplyPrice(..., k.Close, ..., "websocket-kline")` with `EventTime = openTime` | the canonical price can be rolled back to an older candle close; equal timestamps are rejected (see issue 6) |

---

## 3. Price dependency, verified per indicator

| Indicator | Mathematically needs | Actually fed |
| --- | --- | --- |
| RSI (close/high/low) | a series of closes (or highs/lows) | **closed candle** OHLC; no tick ever enters `rsiClose` |
| Heikin-Ashi-of-RSI | current + previous HARSI values | **closed candle** OHLC |
| CT candle colour | current open/close | **closed candle** OHLC |
| CT volume + volume MA | volume series | **closed candle** volume |
| Price EMA (`priceEma`) | a series of closes | **closed candle** closes; the EMA is seeded with an SMA of the first `CTMALength` closes (`indicators.go:107-111`), so it is a plain SMA-based EMA, not the Pine `ta.ema` — numerically close, not identical |
| Price position | latest price vs EMA | the **candle close**, not `market.Price` |
| Intrabar oscillator (hidden) | open candle OHLC + current price | open candle from the WS kline, `Close` overwritten by `market.Price` (correct), but only while `currentOpenCandle` returns non-nil |

**Conclusion:** there is no mixture of sources inside one indicator — each is
purely closed-candle based — but the *application as a whole* mixes three price
notions (trade price in `MarketStore`, candle close in the kline handler, preview
close in the intrabar rule), and only one of them (the preview) is used by a
signal rule.

---

## 4. Engine evaluation dependencies

| Rule | Consumes | Evaluated on | Uses `ss.lastSnap`? | Uses price? | Boundary-gated |
| --- | --- | --- | --- | --- | --- |
| Extreme detection (setup) | `harsiClose`, `harsiColor` | candle close | yes | no | yes (`QualifiesCandle`) |
| Reversal | `harsiColor` + `prevColor` | candle close | yes | no | yes |
| Entry confirmation | `ctColor`, `priceEma` (+ candle close) | candle close | yes | no | yes |
| Exit extreme (regular) | `harsiClose` | candle close | yes | no | yes |
| Exit extreme (**extreme** sensitivity) | `Preview(openCandle + price).HARSI.Close` | **every accepted trade price** | **no — a preview copy** | yes | yes (`QualifiesLiveEvent`) |
| Exit reversal (regular) | `harsiColor` + `prevColor` | candle close | yes | no | yes |
| Unrealised PnL | `market.Price` vs entry | every price event | n/a | yes | n/a |

**Can the engine evaluate with fresh price but stale indicators?** For the
intrabar rule, the price is fresh and the oscillator is recomputed on every
accepted tick, so *not stale* — but the recomputation is a full re-run of the RSI
and HARSI on a **cloned** indicator state, which is only as good as the open
candle it is given (issues 4 and 5).

**Are the engine and the UI synchronised?** No. They are computed from the same
`IndicatorSet`, but the engine's intrabar path uses `Preview`, and the panel
never shows a preview. The UI shows the value the engine uses *at candle close*
and hides the value it uses *between* closes.

### The previously reported exit that "the market met but the engine missed"

The code offers three concrete mechanisms, in decreasing likelihood:

1. **The exit threshold is on the oscillator, not on price** —
   `exitExtremeReached` (`algorithm/engine.go:572`) compares the *HARSI
   oscillator* (`Preview(...).HARSI.Close`, a zero-median RSI-of-Heikin-Ashi
   composite in the −50…+50 range) against `±30`. A price move that "obviously"
   satisfies the exit does not imply the oscillator reached −30/+30, and the
   panel — which shows the *confirmed* oscillator — will not move while the price
   does. This alone reproduces the symptom.
2. **The preview price can be older than the price on screen** — when a kline
   event and a trade event race, `ApplyPrice` rejects the kline price if its
   event time is older (`market.go:60-66`), so `market.Price` stays the trade
   price; but `updateOpenCandle` unconditionally overwrites `ss.openCandle` with
   the kline candle (`manager.go:376-383`), whose `High`/`Low`/`Close` come from
   that same stale kline. The preview then clamps `cc.Close = price` and widens
   `High`/`Low`, so `close` is right, but `high`/`low` may be **stale**, which
   feeds two of the three RSI series. On a wick-driven exit the oscillator can
   therefore read a lower extreme than the market actually printed.
3. **The intrabar rule can stop running entirely** — `currentOpenCandle` returns
   `nil` once `now − openTime > 2 × timeframe` (`manager.go:908-916`). If the
   kline stream stalls (reconnect backoff is 2 s → 30 s, `runWorker`,
   `manager.go:302-335`) the open candle ages out, and an exit-extreme trade can
   no longer be closed intrabar even though `market.Price` keeps updating. The
   same happens if the stream never delivered an open candle at all
   (`ss.openCandle == nil` after a restart until the next kline).
4. **The time gate** — `ExitAtPrice` rejects an event stamped before the
   boundary (`algorithm/engine.go:432`), and `evaluateLocked` prefers
   `marketRow.MarketTime` over `now` (`manager.go:762-766`). If the exchange clock
   lags the local clock by more than `SIGNAL_BOUNDARY_SKEW` (2 s) at the moment of
   the exit, a genuinely live exit can be discarded. It is accepted on the *next*
   tick only if the market time has advanced; if the same event timestamp repeats
   (equal time, equal price → ignored by `ApplyPrice`), the exit is lost.
5. **Ordering hazard** — `applyClosedCandle` takes `ss.mu`, and
   `evaluateSymbol` waits on the same mutex, so a closed-candle evaluation and a
   price evaluation cannot interleave *inside* one stream. Across streams they
   can, but each stream owns its own state, so no out-of-order computation was
   found here. There is no async indicator calculation anywhere: `Update` and
   `Preview` are synchronous.

---

## 5. Diagnostic table

| Indicator Parameter | Calculation Inputs | Current Update Trigger | Current Data Source | Engine Uses Latest Value? | UI Uses Latest Value? |
| --- | --- | --- | --- | --- | --- |
| `harsiColor` | candle H/L/C | candle close | WS/REST closed candle | yes (close rules) | no |
| `harsiOpen` | candle H/L/C + previous HARSI | candle close | closed candle | yes | no |
| `harsiClose` / `oscillator` | candle H/L/C + previous HARSI | candle close | closed candle | yes at close; **preview** intrabar | no |
| `harsiRsi` | close series | candle close | closed candle | yes | no |
| `harsiRawRsi` | close series | candle close | closed candle | display only | no |
| `extremeZone` | `harsiClose` + config | candle close | closed candle | yes (setup) | no |
| `ctColor` | candle O/C | candle close | closed candle | yes (entry) | no |
| `ctVolume` | candle volume | candle close | closed candle | display only | no |
| `ctVolumeMa` | volume series | candle close | closed candle | display only | no |
| `ctMaReady` | volume series | candle close | closed candle | gate for `ctColor` semantics | no |
| `volumeAboveMa` | volume + ma | candle close | closed candle | display only | no |
| `priceEma` | close series | candle close | closed candle | yes (entry) | no |
| `priceEMAReady` | close series | candle close | closed candle | yes (gate) | no |
| `pricePosition` | candle close vs `priceEma` | candle close | closed candle | yes | no |
| *(not displayed)* intrabar oscillator | open candle H/L + **trade price** | **every accepted price tick** | `MarketStore` + open candle | yes | **no** |

---

## 6. Architecture as it stands

1. **One indicator instance per stream**, `strategy.IndicatorSet`
   (`strategy/strategy.go:11`), holding `*indicators.HARSI` and
   `*indicators.CTVolume`. Both are pure structs with no locking of their own;
   `streamRuntime.mu` protects them.
2. **Two entry points**: `Update(candle)` mutates state (called only from
   `processClosedLocked` and warm-up) and `Preview(candle)` clones and computes
   without mutating (`strategy.go:38`).
3. **`lastSnap`** is the single source of the panel and of every closed-candle
   rule. `InputFrom` (`strategy.go:44`) maps a snapshot to the algorithm input.
4. **Publication** happens in `evaluateLocked` on a 750 ms throttle, plus
   immediately on a critical exit.
5. **Consumption on the frontend** is `useSignalSocket` → `mergeSnapshots`
   (newer `updatedAt` wins) → `IndicatorPanel`. There is also a manual
   application-wide refresh (`POST /live/refresh`) that republishes snapshots
   for every stream.

---

## 7. Identified problems and where they originate

| # | Problem | Layer | Severity for "missed exit" |
| --- | --- | --- | --- |
| 1 | The panel shows only confirmed-candle state while an intrabar exit rule runs on a hidden preview; the user cannot see the value that closes the trade | frontend display + backend broadcasting | **high** (explains the report) |
| 2 | Intrabar preview takes `high`/`low` from the last kline candle, which `updateOpenCandle` overwrites even when the kline is older than the canonical price | backend state management (`updateOpenCandle`, `manager.go:370`) | **high** |
| 3 | `currentOpenCandle` returns `nil` after `2 × timeframe`, silently disabling intrabar exits while the price keeps ticking | backend algorithm evaluation (`manager.go:903`) | **high** |
| 4 | `ExitAtPrice` can discard a live exit because `market.MarketTime` is older than the boundary/skew, and the same event never re-fires | backend algorithm evaluation (`engine.go:432`, `manager.go:762`) | **medium** |
| 5 | `handleMarketEvent` applies `k.Close` as the canonical price with `EventTime = openTime`, so a kline can roll the displayed price back to an older candle close | exchange ingestion (`manager.go:352`) | medium |
| 6 | `priceEma` / `pricePosition` use the candle close, never `market.Price`, while the panel label reads "Price vs EMA" | backend calculation (by design, but the label implies otherwise) | low (display) |
| 7 | EMA seeded with an SMA (`indicators.go:107-111`) rather than Pine's first-value seed | backend calculation | low (numerical drift vs source) |
| 8 | `HARSI.Update` returns `Ready:false` and resets `last` when any of the three RSI series is not ready; `Process` ignores non-ready inputs — correct, but it means a restart's first eligible candle can be silently skipped if warm-up was short | backend calculation / startup | low |

Nothing in this list is a cache: there is no TTL cache, no memoisation, and no
asynchronous calculation that could finish out of order. The 750 ms publication
throttle is real but cannot hide a *value* that never changes.

---

## 8. Recommendations (no changes made)

Ordered by how directly they address the reported symptom. Items 1–3 are display
and safety fixes that change no formula; 4–6 are formula/semantic decisions that
need your explicit approval.

1. **Show the intrabar preview in the panel.** Compute `Preview(openCandle +
   price)` in `evaluateLocked` (it is already computed at line 754) and add it to
   `IndicatorSnapshot` as, e.g., `live` values with the source candle and the
   price used, published on the same 750 ms throttle. The panel can then show
   "confirmed (last close)" and "live (forming)" side by side, with a timestamp.
   No calculation changes, no schema changes.
2. **Stop `updateOpenCandle` from overwriting newer candle data.** Only replace
   `ss.openCandle` when the incoming kline's `openTime` is newer, or when it is
   the same candle but its close time is newer; never accept a kline whose
   `Close` disagrees with a strictly newer `market.Price` event. Alternatively,
   rebuild the preview's `high`/`low` as `max/min(openCandle.High, price)` and
   `max/min(openCandle.Low, price)` and treat the kline only as a *seed*.
3. **Do not let the intrabar rule age out silently.** Either synthesise the open
   candle from `market.Price` when `ss.openCandle` is missing or stale (open = the
   first price seen after the bucket start, high/low = running max/min), or
   surface the disabled state in the snapshot and the panel. Today it fails
   closed with no visible signal.
4. **Re-evaluate the boundary gate for live events.** Consider gating on
   `now` (local clock) rather than `market.MarketTime`, or accepting either when
   they disagree by less than the skew; and make a rejected exit event
   retryable rather than lost.
5. **Decide the semantics of `priceEma`/`pricePosition`.** If the intent is
   "price vs EMA", feed the EMA series with closes (as now) but compute the
   *position* against `market.Price`; if the intent is "candle close vs EMA",
   relabel the panel. This is a documented interpretation question
   (`docs/ASSUMPTIONS.md`), not a bug fix.
6. **Confirm the intrabar exit threshold.** If the intent is "the market reached
   the opposite extreme", the threshold should be on price or on the *raw* RSI,
   not on the zero-median HARSI composite. If the intent is the oscillator, keep
   it — but the panel must show it (item 1), or the behaviour will keep looking
   wrong.
7. **Optional hardening.** Publish a `candle_open`/`candle_close` event so the
   panel can show *which* candle the confirmed values belong to (the snapshot
   already carries `lastClosedCandle`, but the panel does not display its open
   time). This removes the "these numbers look frozen" impression without
   changing any calculation.

---

## 9. Files and functions referenced

| File | Functions / sections |
| --- | --- |
| `backend/internal/indicators/indicators.go` | `RSI.Update:36`, `EMA.Update:103`, `SMA.Update:136`, `HARSI.Update:211`, `CTVolume.Update:317`, `ExtremeZone:392`, `Clone:360-390` |
| `backend/internal/strategy/strategy.go` | `IndicatorSet.Update:28`, `IndicatorSet.Preview:38`, `InputFrom:44` |
| `backend/internal/live/manager.go` | `handleMarketEvent:342`, `updateOpenCandle:370`, `applyClosedCandle:387`, `evaluateSymbol:419`, `runWorker:302`, `doRunStream:536`, `processClosedLocked:704`, `evaluateLocked:729`, `currentOpenCandle:903`, `buildIndicatorSnapshot:1223`, `Snapshot()/Snapshots():1279-1320` |
| `backend/internal/live/market.go` | `MarketStore.ApplyPrice:46`, `ApplyTicker`, `IsStale` |
| `backend/internal/exchange/stream_exchanges.go` | binance kline `:60-91`, bybit kline `:162-195`, okx kline `:255-280` (all emit `Price: candle.Close`, `EventTime: openTime`) |
| `backend/internal/algorithm/engine.go` | `Process:97`, `ExitAtPrice:427`, `ExitExtremeReached:458`, `exitExtremeReached:572`, `entryConfirmed:590` |
| `backend/internal/api/handlers_backtests.go` | `getLiveSnapshots:83` |
| `frontend/src/hooks/useSignalSocket.ts` | socket lifecycle, 3 s reconnect |
| `frontend/src/pages/LivePage.tsx` | `mergeSnapshots:76`, snapshot envelope handling |
| `frontend/src/components/IndicatorPanel.tsx` | the whole panel |

---

## 10. What I have not done

No formula, frequency, threshold, schema, endpoint or component was modified, and
nothing was committed. Waiting for your approval before implementing any of the
recommendations above — I would start with items 1–3, which are display/safety
fixes that leave every calculation untouched.
