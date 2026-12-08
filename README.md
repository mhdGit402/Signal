# Signal — HARSI × CT Volume Signal Platform

A self-hosted, deterministic signal platform that ports two TradingView studies into a single Go engine:

- **Heikin-Ashi RSI oscillator** (`heikin ashi rsi oscillator Source.txt`) for extreme detection and reversals.
- **CT Volume candles** (`ct volume indicator Source.txt`) for entry confirmation.

The engine runs live across **Binance, Bybit and OKX** on `1m`, `5m` and `15m`, streams updates over WebSocket, and can replay any historical window candle-by-candle with fees, leverage and a persisted equity curve.

> Signal is an analysis tool. It never places orders and is not financial advice.

---

## Quick start

Requirements: Docker Desktop / Docker Engine with Compose v2.

```bash
docker compose up --build
```

Then open:

| Service | URL |
| --- | --- |
| Web UI | <http://localhost:3000> |
| REST API | <http://localhost:8080/api/v1> |
| Swagger UI | <http://localhost:8080/docs> |
| OpenAPI spec | <http://localhost:8080/api/v1/openapi.yaml> |
| WebSocket | `ws://localhost:8080/ws/v1/signals` |
| Health | <http://localhost:8080/api/v1/health> |

The UI also proxies `/api` and `/ws` through nginx, so everything works from port `3000` alone.

Optional overrides: copy `.env.example` to `.env` and edit ports, credentials, polling interval or exchange base URLs. The stack works without a `.env` file.

To stop:

```bash
docker compose down          # keep the database volume
docker compose down -v       # also delete persisted data
```

---

## What you get

- **Live dashboard** — price, current HARSI/CT state, engine state machine, trade plan, unrealised P&L, live event feed, open setups across all streams.
- **Signal history** — server-side filters (exchange, symbol, timeframe, sensitivity, direction, status, date range), full pagination, and a detail page with every lifecycle event, candle snapshot and config hash.
- **Backtesting** — exchange-native history with warm-up, strict no-lookahead replay, compounding position sizing, fees, leverage, equity curve, drawdown, persisted trades and a saved preset.
- **Settings** — live-only configuration (separate from the backtest preset), exchange enable/disable, engine/stream health.
- **Docs** — in-app strategy documentation plus `docs/` in the repository.

---

## How a signal works

1. **Extreme** — the HARSI oscillator enters an extreme band.
   - Upper extreme → potential **SHORT**.
   - Lower extreme → potential **LONG**.
2. **Reversal** — the HARSI candle flips colour against the extreme.
3. **Confirmation** — the CT candle colour matches the direction **and** price closes beyond the EMA. Only then is an entry taken, at that candle's close.
4. **Exit extreme** — the oscillator reaches the opposite extreme.
5. **Exit reversal** — the HARSI candle flips toward the trade side on a **later** candle; the trade closes at that close.

If the oscillator reaches the opposite extreme before confirmation, the setup is marked `INVALIDATED` and kept in history — never discarded. Every transient transition (`REVERSAL_DETECTED`, `ENTRY_CONFIRMED`, `EXIT_REVERSAL_DETECTED`) is persisted as an event.

See [`docs/ALGORITHM.md`](docs/ALGORITHM.md) for the exact math and state table, and [`docs/ASSUMPTIONS.md`](docs/ASSUMPTIONS.md) for the documented interpretations.

---

## Architecture

```
┌──────────────────────────────┐
│  React + Vite + TypeScript   │  dashboard, history, backtests, settings, docs
│  Tailwind · Recharts         │
└──────────────┬───────────────┘
               │ REST /api/v1 · WS /ws/v1/signals
┌──────────────▼───────────────┐
│  Go + Gin service            │
│  ├─ live stream manager      │  18 streams: 3 exchanges × pairs × 3 TFs
│  ├─ algorithm state machine  │  shared by live + backtest
│  ├─ indicator package        │  Wilder RSI · EMA/SMA · HARSI · CT Volume
│  ├─ backtest worker pool     │  candle replay, no lookahead
│  ├─ exchange adapters        │  Binance · Bybit · OKX
│  └─ WebSocket hub            │  snapshots + incremental events
└──────────────┬───────────────┘
               │ pgx v5
┌──────────────▼───────────────┐
│  PostgreSQL 16               │  candles, signals, events, configs, runs, trades
└──────────────────────────────┘
```

### Project layout

```
backend/
  cmd/server/            entrypoint, graceful shutdown
  internal/api/          Gin router, handlers, OpenAPI spec, Swagger
  internal/algorithm/    state machine + config fingerprint
  internal/backtest/     worker pool and replay engine
  internal/db/           connection + embedded SQL migrations
  internal/domain/       models, validation, timeframe/timezone helpers
  internal/exchange/     Binance, Bybit, OKX adapters and paging
  internal/indicators/   RSI, EMA, SMA, HARSI, CT Volume
  internal/live/         stream orchestration, snapshots, persistence
  internal/store/        hand-written SQL persistence
  internal/strategy/     streaming indicators → algorithm input
  internal/ws/           WebSocket hub and filters
frontend/
  src/components/        UI kit, charts, state machine, tables
  src/pages/             Live, Signals, Signal detail, Backtests, Settings, Docs
  src/lib/               API client, types, formatters
docs/                    algorithm, assumptions, API notes
docker-compose.yml       db + backend + frontend
```

---

## Configuration

### Live vs backtest

Live and backtest configurations are intentionally **separate**:

- Live config lives in the `live_configs` table and is edited from **Settings**.
- The backtest preset lives in `backtest_configs` and is edited from the **Backtests** page.
- Every backtest run snapshots its config as JSONB, so later preset edits never rewrite history.
- Signals carry the indicator parameters and a `configHash` that produced them.

### Defaults

| Parameter | Default | Notes |
| --- | --- | --- |
| RSI length | `10` | Project default (Pine source: 14) |
| Open smoothing | `5` | Project default (Pine source: 1) |
| CT MA length | `30` | Project default (Pine source: 20) |
| CT MA type | `SMA` | `SMA` or `EMA` |
| Sensitivity | `regular` | `regular` band-entry or `high` cross-beyond |
| Bands | `±20` / `±30` | Enter band vs. outer extreme |
| Capital | `10000` | Full capital used as margin per trade |
| Leverage | `1` | 1–125 |
| Fee rate | `0.001` | 0.1% per side |
| Data mode | `candle_close` | Only closed candles drive decisions |

Exchange endpoints can be overridden with `BINANCE_BASE_URL`, `BYBIT_BASE_URL`, `OKX_BASE_URL`.

---

## Testing

Backend unit tests cover the indicator math against batch reference implementations, the full algorithm lifecycle, exchange paging/future-candle filtering, position sizing/fees/drawdown, and config validation:

```bash
cd backend
go test ./...
go vet ./...
```

Frontend type-check and production build:

```bash
cd frontend
npm install
npm run build        # tsc -b && vite build
```

### Manual smoke test

```bash
curl http://localhost:8080/api/v1/health
curl http://localhost:8080/api/v1/live/status
curl "http://localhost:8080/api/v1/signals?limit=5"
```

Then in the UI:

1. Open **Live signals** — confirm streams count and prices update.
2. Open **Backtests** — choose a 7-day window on `1m` and run it; watch progress, then inspect the equity curve and trades.
3. Open **Settings** — change a parameter, save, and confirm streams reload.
4. Open **Signal history** — filter and open a signal to inspect its event timeline.

---

## API

The full contract is embedded in [`backend/internal/api/openapi.yaml`](backend/internal/api/openapi.yaml) and served at `/api/v1/openapi.yaml`. Highlights:

```text
GET    /api/v1/health
GET    /api/v1/exchanges              PATCH /api/v1/exchanges/:code
GET    /api/v1/markets
GET    /api/v1/candles?exchange=&symbol=&timeframe=&limit=
GET    /api/v1/algorithm/config       PUT   /api/v1/algorithm/config
GET    /api/v1/live/status
GET    /api/v1/live/snapshots
GET    /api/v1/signals                (filters + pagination)
GET    /api/v1/signals/active
GET    /api/v1/signals/:id            (includes events)
GET    /api/v1/backtests/config       PUT   /api/v1/backtests/config
POST   /api/v1/backtests
GET    /api/v1/backtests
GET    /api/v1/backtests/:id
GET    /api/v1/backtests/:id/trades
DELETE /api/v1/backtests/:id
WS     /ws/v1/signals?exchange=&symbol=&timeframe=
```

See [`docs/API.md`](docs/API.md) for request/response examples.

---

## Notes & limitations (V1)

- Signal generation only; no order execution, wallets or exchange API keys.
- Funding, slippage and borrow costs are not modelled.
- The forming candle is shown for context and can raise a **provisional exit alert**, but it never confirms an entry or exit.
- Exchange outages postpone evaluation; candles are never interpolated.
- Data is public market OHLCV from each exchange's REST API. Rate limits are respected with paging and polling intervals.

## License

MIT — see [`LICENSE`](LICENSE) if present in your checkout. Provided for research and educational use.
