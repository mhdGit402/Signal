# API guide

Base URL: `http://localhost:8080/api/v1` (the UI also proxies `/api/v1` on port `3000`).

- JSON in, JSON out. Timestamps are RFC 3339 / UTC unless a request explicitly supplies a timezone.
- List endpoints return `{ "data": [...], "total": n, "limit": l, "offset": o }`; single resources return `{ "data": {...} }`.
- Errors return `{ "error": "message" }` with an appropriate HTTP status.
- The canonical, machine-readable contract is `backend/internal/api/openapi.yaml`, served at `/api/v1/openapi.yaml`. Swagger UI: `/docs`.

---

## Health

```bash
curl http://localhost:8080/api/v1/health
```

```json
{
  "status": "ok",
  "version": "1.0.0",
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
    "sensitivity": "regular",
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

Saving reloads the live stream manager; existing signals keep their original config snapshot.

## Live status and snapshots

```bash
curl http://localhost:8080/api/v1/live/status
curl "http://localhost:8080/api/v1/live/snapshots?exchange=binance&timeframe=1m"
```

A snapshot contains price/24h stats, last closed and forming candles, the full indicator state (`harsiOpen`, `harsiClose`, `ctColor`, `priceEma`, …), the current engine state, the active signal (if any), the last 24 hours of signals, and a provisional `exitPending` alert when applicable.

## Signals

```bash
curl "http://localhost:8080/api/v1/signals?exchange=binance&symbol=BTCUSDT&timeframe=1m&direction=SHORT&status=ACTIVE,COMPLETED&limit=25&offset=0"
curl http://localhost:8080/api/v1/signals/active
curl http://localhost:8080/api/v1/signals/<uuid>
```

Filters: `exchange`, `symbol`, `timeframe`, `sensitivity`, `direction`, `status` (comma-separated), `from`, `to`, `limit`, `offset`. `GET /signals/:id` includes the ordered `events` array.

Important signal fields:

```json
{
  "id": "…",
  "exchange": "binance",
  "symbol": "BTCUSDT",
  "timeframe": "1m",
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
  -d '{"initialCapital":10000,"symbol":"BTCUSDT","exchange":"binance","sensitivity":"regular","timeframe":"5m","startTime":"2026-01-01T00:00","endTime":"2026-01-08T00:00","timezone":"UTC","leverage":3,"feeRate":0.001,"ctMaLength":30,"rsiLength":10,"openSmoothing":5}'

# Queue a run
curl -X POST http://localhost:8080/api/v1/backtests \
  -H 'Content-Type: application/json' \
  -d '{"initialCapital":10000,"symbol":"BTCUSDT","exchange":"binance","sensitivity":"regular","timeframe":"5m","startTime":"2026-01-01T00:00","endTime":"2026-01-08T00:00","timezone":"UTC","leverage":3,"feeRate":0.001,"ctMaLength":30,"rsiLength":10,"openSmoothing":5}'

# Poll
curl http://localhost:8080/api/v1/backtests
curl http://localhost:8080/api/v1/backtests/<uuid>
curl http://localhost:8080/api/v1/backtests/<uuid>/trades?limit=100
```

A run moves through `pending → running → completed | failed`; `progress` is 0–100 and `candlesProcessed` updates during replay. `summary` is populated on completion. Trades are persisted before the run is marked complete.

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
| `error` | `{ message }` for a stream-level problem |

Clients should reconnect with backoff. The reference UI reconnects after 3 seconds and merges snapshots by `(exchange, symbol, timeframe)`.

## cURL examples for the full flow

```bash
# 1. Health
curl -s http://localhost:8080/api/v1/health | jq

# 2. Confirm streams are running
curl -s http://localhost:8080/api/v1/live/status | jq '.count, .config'

# 3. Inspect the latest snapshot
curl -s "http://localhost:8080/api/v1/live/snapshots?exchange=binance&symbol=BTCUSDT&timeframe=1m" | jq '.data[0].indicators'

# 4. Queue a 3-day 1m backtest
curl -s -X POST http://localhost:8080/api/v1/backtests \
  -H 'Content-Type: application/json' \
  -d '{"initialCapital":10000,"symbol":"BTCUSDT","exchange":"binance","sensitivity":"regular","timeframe":"1m","startTime":"2026-01-01T00:00","endTime":"2026-01-04T00:00","timezone":"UTC","leverage":1,"feeRate":0.001,"ctMaLength":30,"rsiLength":10,"openSmoothing":5}' | jq
```
