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

## 5. Regular vs. high sensitivity

- **Regular** requires the oscillator to *enter* the band `[20, 30]` / `[−30, −20]`. Merely exceeding `30` without a bar inside the band does not arm a setup. The band entry test is `previous < band && current >= band && current <= extreme`.
- **High** requires a complete cross beyond the outer threshold: `previous <= ±30 && current > +30` (or the mirror for the negative side). A value equal to `±30` does not qualify.

Exit extremes always use the outer threshold for both sensitivities.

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

Only **closed** candles drive state transitions. The forming candle and ticker are used for:

- display price and 24h statistics,
- unrealised P&L,
- a clearly labelled **provisional exit alert** (`exit_pending`) when the live candle already shows the exit colour.

A provisional alert never confirms an exit, never creates an entry and is not persisted as a completed signal transition.

## 10. Backtest warm-up and range

The backtester fetches warm-up candles before `startTime` so every indicator is seeded, but the first eligible decision candle is at or after `startTime`. It never looks at a candle whose close time is after `endTime`, and it force-closes any open trade at the final available candle with `exitReason = END_OF_PERIOD`.

## 11. Cost model

- Fee rate is charged on **both** entry and exit notional.
- Funding, slippage, borrow and spread are not modelled in V1.
- 100% of current capital is used as margin per trade; notional = margin × leverage.

## 12. Data gaps and exchange availability

Public OHLCV is used exactly as returned. The engine does not interpolate missing candles or synthesise bars during an exchange outage. When a new candle arrives after a gap, the state machine evaluates it as the next closed candle.

Binance uses `https://api.binance.com` with documented fallbacks (`data-api.binance.vision`, `api1.binance.com`) if the primary host fails. Bybit and OKX use their public v5/v5 REST endpoints. No API keys are required.

## 13. Persistence identity

Signals are upserted on `(exchange, symbol, timeframe, direction, extreme_time, config_hash)`. This makes live recomputation idempotent while allowing signals produced under different configurations to coexist. A signal stores the parameters and hash that produced it.

## 14. Symbols and market defaults

The demo seeds `BTCUSDT` and `SOLUSDT` (rendered as `BTC-USDT` / `SOL-USDT` for OKX at the adapter boundary). The live manager runs the configured symbol across the enabled exchanges and all selected timeframes. A symbol that is unsupported by an exchange surfaces as a stream error rather than silently disappearing.

## 15. Timezones

Backtest `startTime` / `endTime` are entered as local datetimes and paired with an IANA timezone. The backend parses them in that zone and converts to UTC before use. Invalid timezones are rejected by validation. Live timestamps are UTC (sent as RFC 3339) and rendered in the browser's locale.
