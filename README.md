# Signal — HARSI × CT Volume Signal Platform

A self-hosted, deterministic signal platform that ports two TradingView studies into a single Go engine:

- **Heikin-Ashi RSI oscillator** (`heikin ashi rsi oscillator Source.txt`) for extreme detection and reversals.
- **CT Volume candles** (`ct volume indicator Source.txt`) for entry confirmation.

The engine runs live across **Binance, Bybit and OKX** on `1m`, `5m` and `15m`, maintains a resilient exchange WebSocket per pair with REST recovery, and evaluates every closed candle as it arrives. A single authoritative latest-price row per exchange+symbol feeds every panel and the real-time exit evaluator, while confirmed candle data stays separate from the continuous price. It can also replay any historical window candle-by-candle with fees, leverage, compound or independent capital and a persisted equity curve.

> Signal is an analysis tool. It never places orders and is not financial advice.

**Current version: 1.2.0** — see [`docs/CHANGELOG.md`](docs/CHANGELOG.md) for the zero-day update (real-time sync, entry/exit sensitivity, capital modes, responsive UI).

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

- **Live dashboard** — continuous exchange WebSocket prices, canonical latest price shared by every panel, current HARSI/CT state, engine state machine, trade plan, unrealised P&L, live event feed, provisional exit alerts and open setups across all streams.
- **Forward-only generation** — historical candles only warm the indicators (RSI, Heikin Ashi, moving averages, CT Volume). An explicit, persisted signal-generation boundary is drawn once the market sync and warm-up succeed, and signals are produced only from market events after it. Restarts recover the open trade and rebuild indicators without regenerating or duplicating anything.
- **Real-time evaluation** — closed candles drive entries/exits; with `extreme` exit sensitivity the engine also checks the live price intrabar so a confirmed opposite-extreme exit is recorded once, immediately.
- **Signal history** — server-side filters (scope, exchange, symbol from the pair registry, timeframe, entry sensitivity, exit sensitivity, direction, status, date range), a filtered summary computed from the exact same predicate, full pagination, and a detail page with every lifecycle event, candle snapshot and config hash. The default scope is `forward`, so pre-policy rows are preserved and auditable but never mixed into live-generated history.
- **Backtesting** — exchange-native history with warm-up, strict no-lookahead replay, **compound or independent capital**, separate entry/exit sensitivity, fees, leverage, equity curve, drawdown, persisted trades and a saved preset.
- **Application-wide refresh** — one manual refresh runs a single backend cycle shared by all sections; concurrent callers share the in-flight cycle and every stream in the report carries the same update id.
- **Responsive UI** — fixed desktop sidebar and mobile bottom navigation, accessible refresh controls, a matching favicon and a local/UTC timestamp display toggle that never changes stored data.
- **Settings** — live-only configuration (separate from the backtest preset), exchange enable/disable, engine/stream health.
- **Docs** — in-app strategy documentation plus `docs/` in the repository.

---

## Forward-only startup

Startup follows a fixed sequence, and no signal can be produced before it
finishes:

1. Load the live config and initialize the stream manager.
2. Open the exchange WebSocket connections.
3. Fetch historical closed candles and synchronize the latest confirmed candle
   and current price.
4. Warm the indicators with up to `WARMUP_CANDLES` closed candles — RSI, Heikin
   Ashi, moving averages, CT Volume and every rolling calculation. These candles
   are **never** passed through the signal state machine.
5. Draw the signal-generation boundary (`ready time − SIGNAL_BOUNDARY_SKEW`,
   default 2 s) and persist the session: session id, initialization timestamp,
   signal start timestamp, last processed candle per symbol/timeframe, and
   readiness.
6. Mark the engine ready and evaluate only later market events.

A closed candle is evaluated only when it closes at or after the boundary, so
the candle that was already in progress during startup is not signalled. Intrabar
events (Extreme Exit Sensitivity) are only considered after the boundary and each
is applied once.

On a restart the engine rebuilds indicator state from history, adopts the
persisted open trade with its lifecycle intact, and resumes from a new boundary:
the same signal, entry or exit is never recorded twice, and an active trade is
never discarded.

`GET /api/v1/live/session` reports the boundary, the phase and first eligible
candle of every stream, and any recovered trade. Signals carry
`generationMode: "forward"` with their `sessionId`; rows recorded before this
policy are marked `legacy` and stay available through `scope=legacy`.

See [`docs/FORWARD_ONLY.md`](docs/FORWARD_ONLY.md) for the exact sequence, the
boundary rules, recovery behaviour and the tests that lock them in.

---

## How a signal works

1. **Extreme** — the HARSI oscillator enters an extreme band.
   - Upper extreme → potential **SHORT**.
   - Lower extreme → potential **LONG**.
2. **Reversal** — the HARSI candle flips colour against the extreme.
3. **Confirmation** — the CT candle colour matches the direction **and** price closes beyond the EMA. Only then is an entry taken, at that candle's close.
4. **Exit extreme** — the oscillator reaches the opposite extreme.
5. **Exit reversal** — with **regular** exit sensitivity, the HARSI candle flips toward the trade side on a **later** candle and the trade closes at that close. With **extreme** exit sensitivity, the trade closes on the first opposite-extreme touch (live price is checked intrabar); the exit is recorded exactly once.

Entry and exit sensitivity are independent. Entry sensitivity (`regular` band entry vs `high` cross beyond) never relaxes the exit rule, and vice versa.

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
| Entry sensitivity | `regular` | `regular` band-entry or `high` cross-beyond |
| Exit sensitivity | `regular` | `regular` reverted-colour candle or `extreme` first opposite-extreme touch |
| Bands | `±20` / `±30` | Enter band vs. outer extreme |
| Capital | `10000` | Live capital used as margin per trade |
| Capital mode (backtest) | `compound` | `compound` shared pool or `independent` fixed capital per trade |
| Leverage | `1` | 1–125 |
| Fee rate | `0.001` | 0.1% per side |
| Data mode | `candle_close` | Only closed candles drive decisions |
| Warm-up candles | `600` | `WARMUP_CANDLES` (min 50); indicator initialization only, never signalled |
| Boundary skew | `2s` | `SIGNAL_BOUNDARY_SKEW`; tolerates exchange clock skew at the boundary |
| Calculation mode | `candle_close` | `dataMode` on the live configuration: `candle_close` or `realtime` (see [docs/CALCULATION_MODES.md](docs/CALCULATION_MODES.md)) |
| Initial sync timeout | `45s` | `INITIAL_SYNC_TIMEOUT`; a stream that misses it reports `failed` instead of signalling |
| Time display | device local | Local/UTC toggle is display-only; storage and transport stay UTC |

Exchange endpoints can be overridden with `BINANCE_BASE_URL`, `BYBIT_BASE_URL`, `OKX_BASE_URL`.
If `api.binance.com` is blocked on your network, set `BINANCE_BASE_URL=https://data-api.binance.vision`
(the backend also falls back to that mirror automatically).

---

## Testing

Backend unit tests cover the indicator math against batch reference implementations, the full algorithm lifecycle, independent entry/exit sensitivity, real-time `ExitAtPrice` idempotency, non-mutating intrabar previews, the live open-candle freshness guard, compound vs independent capital, canonical market-price ordering/staleness, optional signal filters, schema migration and the OpenAPI contract. Migration integration tests run when `TEST_DATABASE_URL` points at a throwaway Postgres instance.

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
GET    /api/v1/live/markets           (authoritative latest price per pair)
POST   /api/v1/live/refresh           (one shared application-wide cycle)
GET    /api/v1/signals                (filters + pagination)
GET    /api/v1/signals/summary        (same filters, aggregated metrics)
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

## Notes & limitations

- Signal generation only; no order execution, wallets or exchange API keys.
- Funding, slippage, borrow and spread costs are not modelled.
- Only **closed** candles confirm entries, exits and invalidation. The forming candle is shown for context and can raise a **provisional exit alert**; it never confirms a regular exit. The one exception is an `extreme` exit, which intentionally evaluates the latest market price intrabar and records the exit once.
- The latest market price (WebSocket/restored) and the last confirmed candle are deliberately distinct. Stale prices are labelled and never overwrite newer rows.
- Exchange outages postpone evaluation; candles are never interpolated. WebSocket clients reconnect with backoff and the engine recovers gaps over REST.
- Data is public market OHLCV from each exchange. Rate limits are respected with paging and polling intervals.

## License

MIT — see [`LICENSE`](LICENSE) if present in your checkout. Provided for research and educational use.
