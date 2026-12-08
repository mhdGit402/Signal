# API guide

Base URL: `http://localhost:8080/api/v1` (the UI also proxies `/api/v1` on port `3000`).

- JSON in, JSON out. Timestamps are RFC 3339 / UTC unless a request explicitly supplies a timezone.
- List endpoints return `{ "data": [...], "total": n, "limit": l, "offset": o }`; single resources return `{ "data": {...} }`.
- Errors return `{ "error": "message" }` with an appropriate HTTP status.
- The canonical, machine-readable contract is `backend/internal/api/openapi.yaml`, served at `/api/v1/openapi.yaml`. Swagger UI: `/docs`.
- The latest market price and the last confirmed candle are separate fields. `price` is the authoritative, continuously updated price; `lastClosedCandle` is the confirmed data the strategy uses. Display timestamps are converted to local/UTC only in the client — the API always transports UTC.

---

## Health

```bash
curl http://localhost:8080/api/v1/health
```

```json
{
  "status": "ok",
  "version": "1.2.0",
  "database": "up",
  "time": "2026-01-01T00:00:00Z",
  "liveStreams": 18,
  "liveConfigLoaded": true
}
```

## Exchanges and markets

```bash
curl http://localhost:8080/api/v1/exchanges
curl -X PATCH http://localhost:8080/api/v1/exchanges/bybit \
  -H 'Content-Type: application/json' -d '{"enabled":false}'
curl http://localhost:8080/api/v1/markets
```

## Candles

```bash
curl "http://localhost:8080/api/v1/candles?exchange=binance&symbol=BTCUSDT&timeframe=5m&limit=200"
```

`limit` defaults to 200 and is capped by the backend. Candles are returned oldest → newest.

## Live algorithm configuration

```bash
curl http://localhost:8080/api/v1/algorithm/config
```

```bash
curl -X PUT http://localhost:8080/api/v1/algorithm/config \
  -H 'Content-Type: application/json' \
  -d '{
    "exchange": "binance",
    "symbol": "BTCUSDT",
    "timeframes": ["1m", "5m", "15m"],
    "entrySensitivity": "regular",
    "exitSensitivity": "regular",
    "rsiLength": 10,
    "openSmoothing": 5,
    "ctMaLength": 30,
    "ctMaType": "SMA",
    "dataMode": "candle_close",
    "upperBand": 20,
    "upperExtreme": 30,
    "lowerBand": -20,
    "lowerExtreme": -30,
    "capital": 10000,
    "leverage": 1,
    "feeRate": 0.001
  }'
```

`entrySensitivity` is `regular` (enter the 20…30 band) or `high` (cross beyond ±30). `exitSensitivity` is independent: `regular` waits for a reverted-colour closed candle, `extreme` closes on the first opposite-extreme touch and also checks the live price intrabar. Saving reloads the live stream manager; existing signals keep their original config snapshot.

`dataMode` selects the global calculation mode (see [CALCULATION_MODES.md](CALCULATION_MODES.md)):

| Value | Meaning |
| --- | --- |
| `candle_close` (default) | Indicators and conditions use confirmed, closed candles only. |
| `realtime` | Indicators are recalculated from the forming candle plus the latest trade price on every tick, on top of the confirmed baseline. |

The mode is persisted and applies to every stream and timeframe after a restart.

## Live status and snapshots

```bash
curl http://localhost:8080/api/v1/live/status
curl "http://localhost:8080/api/v1/live/snapshots?exchange=binance&timeframe=1m"
curl http://localhost:8080/api/v1/live/markets
curl -X POST http://localhost:8080/api/v1/live/refresh
```

A snapshot contains the canonical `price`/24h stats, `lastClosedCandle`, `openCandle`, the full indicator state (`harsiOpen`, `harsiClose`, `ctColor`, `priceEma`, …), the current engine state, the active signal (if any), the last 24 hours of signals, `market`/`marketStale`, and a provisional `exitPending` alert when applicable.

`GET /live/markets` returns the authoritative latest-price row per exchange+symbol (price, rolling stats, sequence, connection state, `updateId`). `POST /live/refresh` runs one application-wide refresh cycle: it validates/retrieves prices, recalculates every price-dependent value, updates the engine and persists canonical state before returning `{ report, snapshots, markets, serverTime }`. Concurrent callers share the in-flight cycle, and every stream in `report.streams` carries the same `report.updateId`.

### Forward-only session

```bash
curl http://localhost:8080/api/v1/live/session
curl http://localhost:8080/api/v1/signals/history
```

`GET /live/session` returns the startup contract of the running engine:

```json
{
  "data": {
    "sessionId": "5f0c…",
    "startedAt": "2026-01-01T00:00:00Z",
    "readyAt": "2026-01-01T00:00:04Z",
    "signalStartAt": "2026-01-01T00:00:03.998Z",
    "status": "ready",
    "mode": "forward",
    "warmupCandles": 600,
    "recovered": false,
    "count": 3,
    "readyCount": 3,
    "streams": [
      {
        "exchange": "binance",
        "symbol": "BTCUSDT",
        "timeframe": "1m",
        "phase": "ready",
        "ready": true,
        "signalStartAt": "2026-01-01T00:00:03.998Z",
        "firstEligibleCandleOpen": "2026-01-01T00:00:00Z",
        "lastProcessedCandleOpen": "2026-01-01T00:05:00Z",
        "warmupCandles": 600,
        "awaitingFirstCandle": false
      }
    ]
  }
}
```

No signal may be generated from a market event before `signalStartAt`. Historical
candles used for warm-up appear only as `warmupCandles`; they never produce a
signal. `firstEligibleCandleOpen` is the first complete candle whose close is at
or after the boundary, `awaitingFirstCandle` stays true until it is processed,
and `recoveredSignalId` names the persisted open trade adopted on restart.

`GET /signals/history` returns `forwardSignals`, `legacySignals`,
`totalSignals`, the current `session` and the last ten `recentSessions`, so a
client can explain what a history view contains without loading rows.

## Signals

```bash
curl "http://localhost:8080/api/v1/signals?scope=forward&exchange=binance&symbol=BTCUSDT&timeframe=1m&entrySensitivity=regular&exitSensitivity=extreme&direction=SHORT&status=ACTIVE,COMPLETED&limit=25&offset=0"
curl "http://localhost:8080/api/v1/signals/summary?exchange=binance&from=2026-01-01T00:00:00Z"
curl http://localhost:8080/api/v1/signals/active
curl http://localhost:8080/api/v1/signals/<uuid>
```

Filters: `scope`, `sessionId`, `exchange`, `symbol` (validated against the trading-pair registry), `timeframe`, `entrySensitivity`, `exitSensitivity`, `direction`, `status` (comma-separated), `from`, `to`, `limit`, `offset`. The deprecated `sensitivity` alias is still accepted for `entrySensitivity`. All filters except `scope` are optional and one-sided date bounds are allowed.

`scope` selects which generation produced the rows:

| scope | returns |
| --- | --- |
| `forward` (default) | signals generated by this application after a signal-generation boundary |
| `all` | every stored signal, including pre-policy rows |
| `legacy` | only rows recorded before the forward-only policy |
| `session` | rows of the session in `sessionId` (matches nothing without one) |

Pre-policy rows are preserved, not deleted: they carry `generationMode: "legacy"`
and no `sessionId`, so they can never be presented as live-generated signals.

`GET /signals/summary` applies **exactly the same predicate** as `/signals` and returns `totalSignals`, `confirmedEntries`, `completed`, `open`, wins/losses/breakeven, win rate, realized PnL, average win/loss/duration, long/short counts, liquidations and total fees. Open setups are excluded from completed-trade metrics. `GET /signals/:id` includes the ordered `events` array.

Important signal fields:

```json
{
  "id": "…",
  "exchange": "binance",
  "symbol": "BTCUSDT",
  "timeframe": "1m",
  "entrySensitivity": "regular",
  "exitSensitivity": "extreme",
  "direction": "SHORT",
  "status": "ACTIVE",
  "state": "WAITING_EXIT_EXTREME",
  "extremeZone": "POSITIVE",
  "extremeValue": 27.4,
  "extremeTime": "2026-01-01T00:00:00Z",
  "reversalTime": "2026-01-01T00:03:00Z",
  "entryTime": "2026-01-01T00:04:00Z",
  "entryPrice": 42100.5,
  "unrealizedPnl": 12.4,
  "quantity": 0.2375,
  "margin": 10000,
  "leverage": 1,
  "fees": 20.0,
  "configHash": "…",
  "sessionId": "5f0c…",
  "generationMode": "forward",
  "generatedAt": "2026-01-01T00:05:01Z",
  "sourceEventTime": "2026-01-01T00:05:00Z",
  "events": [ { "eventType": "EXTREME_DETECTED", "candleTime": "…" } ]
}
```

## Backtests

```bash
# Preset
curl http://localhost:8080/api/v1/backtests/config

# Save preset
curl -X PUT http://localhost:8080/api/v1/backtests/config \
  -H 'Content-Type: application/json' \
  -d '{"initialCapital":10000,"symbol":"BTCUSDT","exchange":"binance","entrySensitivity":"regular","exitSensitivity":"regular","capitalMode":"compound","timeframe":"5m","startTime":"2026-01-01T00:00","endTime":"2026-01-08T00:00","timezone":"UTC","leverage":3,"feeRate":0.001,"ctMaLength":30,"rsiLength":10,"openSmoothing":5}'

# Queue a run
curl -X POST http://localhost:8080/api/v1/backtests \
  -H 'Content-Type: application/json' \
  -d '{"initialCapital":10000,"symbol":"BTCUSDT","exchange":"binance","entrySensitivity":"regular","exitSensitivity":"extreme","capitalMode":"independent","timeframe":"5m","startTime":"2026-01-01T00:00","endTime":"2026-01-08T00:00","timezone":"UTC","leverage":3,"feeRate":0.001,"ctMaLength":30,"rsiLength":10,"openSmoothing":5}'

# Poll
curl http://localhost:8080/api/v1/backtests
curl http://localhost:8080/api/v1/backtests/<uuid>
curl http://localhost:8080/api/v1/backtests/<uuid>/trades?limit=100
```

`capitalMode` is `compound` (one shared pool, positions compound, the run stops on liquidation/capital exhaustion) or `independent` (every trade receives the full initial capital and the run continues after losers, with aggregate results). A run moves through `pending → running → completed | failed`; `progress` is 0–100 and `candlesProcessed` updates during replay. `summary` is populated on completion. Trades are persisted before the run is marked complete.

Delete a run (and its trades):

```bash
curl -X DELETE http://localhost:8080/api/v1/backtests/<uuid>
```

## WebSocket

Connect to `ws://localhost:8080/ws/v1/signals` (or `ws://localhost:3000/ws/v1/signals` through the UI proxy).

Optional query filters: `exchange`, `symbol`, `timeframe`. On connect the server sends a `snapshot` envelope for every matching stream. Subsequent envelopes are incremental.

```json
{
  "type": "snapshot",
  "exchange": "binance",
  "symbol": "BTCUSDT",
  "timeframe": "1m",
  "data": { "...": "LiveSnapshot" },
  "timestamp": "2026-01-01T00:00:05Z"
}
```

Envelope types:

| Type | Payload |
| --- | --- |
| `snapshot` | full `LiveSnapshot` (initial + periodic updates) |
| `signal` | `Signal` — any persisted transition |
| `exit_pending` | `{ signal, pending }` — provisional, unconfirmed exit alert |
| `refresh` | `{ report, snapshots }` — one application-wide cycle with a shared `updateId` |
| `error` | `{ message }` for a stream-level problem |

Clients should reconnect with backoff. The reference UI reconnects with exponential backoff, merges snapshots by `(exchange, symbol, timeframe)` keeping the newest `updatedAt`, and applies `refresh` envelopes atomically so every panel shows the same cycle.

## cURL examples for the full flow

```bash
# 1. Health
curl -s http://localhost:8080/api/v1/health | jq

# 2. Confirm streams are running
curl -s http://localhost:8080/api/v1/live/status | jq '.count, .config'

# 3. Inspect the latest snapshot
curl -s "http://localhost:8080/api/v1/live/snapshots?exchange=binance&symbol=BTCUSDT&timeframe=1m" | jq '.data[0].indicators'

# 4. Run one application-wide refresh
curl -s -X POST http://localhost:8080/api/v1/live/refresh | jq '.data.report.updateId, .data.report.snapshotCount'

# 5. Filtered history summary
curl -s "http://localhost:8080/api/v1/signals/summary?exchange=binance" | jq

# 6. Queue a 3-day 1m backtest
curl -s -X POST http://localhost:8080/api/v1/backtests \
  -H 'Content-Type: application/json' \
  -d '{"initialCapital":10000,"symbol":"BTCUSDT","exchange":"binance","entrySensitivity":"regular","exitSensitivity":"regular","capitalMode":"compound","timeframe":"1m","startTime":"2026-01-01T00:00","endTime":"2026-01-04T00:00","timezone":"UTC","leverage":1,"feeRate":0.001,"ctMaLength":30,"rsiLength":10,"openSmoothing":5}' | jq
```
