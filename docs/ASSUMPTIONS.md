# Assumptions and interpretations

The V1 specification and the two Pine scripts leave a few details unspecified or internally inconsistent. Every choice below is implemented deliberately; none of them silently change the source math.

## 1. HARSI oscillator export

The HARSI source builds a Heikin-Ashi candle from zero-centred RSIs but does not name an exported oscillator value. The platform uses the **HARSI candle close (`haClose`)** for extreme detection and exposes it as `oscillator`. Raw close RSI is also returned as `harsiRawRsi`.

Candle colour is `green` when `haClose > haOpen`, otherwise `red`. A doji (`close == open`) is treated as **red**, matching the source's strict greater-than test.

## 2. Open smoothing warm-up

The source uses `(openRSI + closeRSI) / 2` for the first `smoothing` bars where `_open[smoothing]` is still `na`, then switches to the recursive `(prevOpen × S + prevClose) / (S + 1)`. Because `_open` is itself `na` for every bar of the RSI warm-up, the seed formula applies for the first `smoothing` **RSI-ready** bars, not the first `smoothing` raw bars. The implementation counts RSI-ready bars and only switches to the recursive formula once that count reaches `smoothing`. The implementation follows the source even when `smoothing = 1`.

## 3. Price EMA added to CT Volume

The CT Volume source only provides volume moving averages and candle body colour. The entry rule requires price to be beyond an EMA, so the platform adds:

```
priceEMA = EMA(close, ctMaLength)
```

This is exposed as `priceEma` / `priceEmaReady` / `pricePosition` in indicator snapshots. It is an explicit extension, not a silent change to the CT math.

## 4. SHORT price confirmation

The specification literally says price must be "above" the EMA for entry. For SHORT setups that would contradict the directional logic of the model. The platform interprets the rule directionally:

- LONG: close **above** EMA.
- SHORT: close **below** EMA.

This is the only place where the literal text is intentionally reinterpreted. It is documented here, in the in-app docs, and in the UI trade-plan explanation.

## 5. Entry vs. exit sensitivity

Entry and exit sensitivity are independent and persisted separately.

**Entry sensitivity** controls when a setup is armed:

- **Regular** requires the oscillator to *enter* the band `[20, 30]` / `[−30, −20]`. Merely exceeding `30` without a bar inside the band does not arm a setup. The band entry test is `previous < band && current >= band && current <= extreme`.
- **High** requires a complete cross beyond the outer threshold: `previous <= ±30 && current > +30` (or the mirror for the negative side). A value equal to `±30` does not qualify.

**Exit sensitivity** controls how a trade closes after the opposite outer extreme is reached:

- **Regular** waits for a reverted-colour closed candle strictly later than the exit extreme.
- **Extreme** closes on the first opposite-extreme touch; the live engine also checks the latest market price intrabar and records the exit once.

Exit monitoring always uses the outer threshold. Changing exit sensitivity never relaxes or changes the entry conditions.

## 6. Same-candle transitions

- Extreme → reversal → entry confirmation **may** complete on one closed candle. The engine emits the intermediate events and opens the trade at that candle's close.
- The **exit reversal may not** complete on the same candle that first reaches the exit extreme. The extreme is recorded, and confirmation waits for the next candle. This prevents a single candle from both triggering and closing the exit.

## 7. Extreme → opposite extreme

If the opposite extreme arrives before confirmation, the setup is invalidated with reason `OPPOSITE_EXTREME_BEFORE_CONFIRMATION`. The opposite extreme immediately arms a fresh setup. No setup is deleted.

## 8. Direction of exit colour

- SHORT setup: exits on the first **red** HARSI candle after a negative extreme.
- LONG setup: exits on the first **green** HARSI candle after a positive extreme.

This follows the explicit exit table rather than reusing the reversal colour.

## 9. Live evaluation

Only **closed** candles drive entries, regular exits and invalidation. The forming candle and the canonical latest price are used for:

- display price and 24h statistics,
- unrealised P&L,
- a clearly labelled **provisional exit alert** (`exit_pending`) when the live candle already shows the required exit colour,
- **extreme exit evaluation**: the forming candle is previewed with the latest market price, and an opposite-extreme touch closes the trade immediately. This is intentional and is the only intrabar transition; it is idempotent (`ExitAtPrice`), so a repeated event cannot double-close the trade.

A provisional alert never confirms a regular exit, never creates an entry and is not persisted as a completed signal transition. The latest market price and the last confirmed candle are separate values throughout the API and UI.

## 10. Backtest warm-up and range

The backtester fetches warm-up candles before `startTime` so every indicator is seeded, but the first eligible decision candle is at or after `startTime`. It never looks at a candle whose close time is after `endTime`, and it force-closes any open trade at the final available candle with `exitReason = END_OF_PERIOD`.

## 11. Cost model and capital allocation

- Fee rate is charged on **both** entry and exit notional.
- Funding, slippage, borrow and spread are not modelled.
- Live trades use the configured capital as margin (100% of it); notional = margin × leverage.
- Backtests choose a capital mode:
  - **Compound** (default): one shared pool, each trade's margin is the current capital, and the run stops on liquidation or capital exhaustion.
  - **Independent**: every trade receives the full initial capital, losers do not reduce the next trade, and results are aggregated.
- A loss is clamped at the allocated margin and flagged `liquidated`; capital is floored at zero.

## 12. Data gaps and exchange availability

Public OHLCV is used exactly as returned. The engine does not interpolate missing candles or synthesise bars during an exchange outage. When a new candle arrives after a gap, the state machine evaluates it as the next closed candle.

Binance uses `https://api.binance.com` with documented fallbacks (`data-api.binance.vision`, `api1.binance.com`) if the primary host fails. Bybit and OKX use their public v5/v5 REST endpoints. No API keys are required.

## 13. Persistence identity

Signals are upserted on `(exchange, symbol, timeframe, direction, extreme_time, config_hash)`. This makes live recomputation idempotent while allowing signals produced under different configurations to coexist. A signal stores the parameters and hash that produced it.

## 14. Symbols and market defaults

The demo seeds `BTCUSDT` and `SOLUSDT` (rendered as `BTC-USDT` / `SOL-USDT` for OKX at the adapter boundary). The live manager runs the configured symbol across the enabled exchanges and all selected timeframes. A symbol that is unsupported by an exchange surfaces as a stream error rather than silently disappearing.

## 15. Timezones and display

Backtest `startTime` / `endTime` are entered as local datetimes and paired with an IANA timezone. The backend parses them in that zone and converts to UTC before use. Invalid timezones are rejected by validation.

Every stored and transported timestamp is UTC (RFC 3339). The UI offers a local/UTC display toggle persisted in `localStorage`; it changes rendering only and never affects calculations, filters or persisted data. The toggle defaults to the device time zone.

## 16. Canonical price vs. confirmed candle

`price` (and `market`) is the authoritative latest market price, continuously updated from exchange WebSockets with REST fallback. `lastClosedCandle` / `openCandle` are confirmed/unconfirmed candle data used by the strategy. They are deliberately distinct: the latest price never silently replaces the closed candle that the state machine evaluates, and the closed candle never overrides a newer live price. The `MarketStore` rejects older or duplicate timestamps and flags stale prices.
