# Signal

**A self-hosted crypto signal engine and backtesting workbench — clear rules, full history, no black box.**

Signal watches public market data from **Binance, Bybit and OKX** and combines two well-known TradingView studies — a **Heikin-Ashi RSI oscillator** for spotting extremes and reversals, and **CT Volume candles** for confirming entries — into simple, rule-based signals on `1m`, `5m` and `15m` charts. It also lets you replay any historical window candle by candle to see how the same rules would have performed, with fees, leverage and your choice of capital model.

Everything runs on your own machine. No accounts, no exchange API keys, no orders — just transparent logic, a live dashboard and an audit trail for every signal and trade.

> **Signal is a research and analysis tool. It never places orders and is not financial advice.**

**Current version: 1.5.3** — see [`docs/CHANGELOG.md`](docs/CHANGELOG.md) for what changed since 1.2.0 (forward-only signal generation, a real-time calculation mode, extreme exits, parallel setups and simulated real-time backtests).

---

## Who is it for?

- **Traders** who want to test a repeatable rule set instead of trusting a black box.
- **Developers and researchers** who want a self-hosted, inspectable pipeline built with Go, PostgreSQL and React.
- **Learners** who want to see exactly how indicator extremes, reversals and candle confirmations fit together.

## What you get

- **Live market dashboard** — continuous prices from all three exchanges, current indicator state, open setups, trade plans and unrealised P&L across every stream, all fed by one consistent live price per market.
- **Signals you can explain** — every step of a setup (extreme, reversal, confirmation, invalidation, exit) is stored as an event with its indicator values and configuration fingerprint.
- **Forward-only, restart-safe generation** — history is used only to warm up the indicators. Signals are generated only from market events after an explicit, persisted startup boundary, so a restart never rewrites the past or duplicates a trade.
- **Two calculation modes** — evaluate confirmed candle closes (default) or switch to real-time mode, where the forming candle and the latest price are recalculated continuously.
- **Independent entry and exit sensitivity** — choose how strict confirmation must be and how an exit is triggered, without one relaxing the other. An `extreme` exit can complete a trade on the first opposite-extreme touch, recorded exactly once.
- **Parallel setup tracking** — an open trade no longer blocks new setups in either direction; developing setups are followed and restored across restarts.
- **Backtesting you can inspect** — replay any historical window candle by candle with warm-up, strict no-lookahead evaluation, fees, leverage, compound or independent capital, equity curve, drawdown and persisted trades. Real-time runs are simulated rather than approximated.
- **Signal history** — filter by exchange, symbol, timeframe, sensitivity, direction, status or date range; inspect a full timeline for any signal; keep pre-policy rows separate and auditable.
- **Responsive UI** — desktop and mobile layouts, accessible controls, local/UTC time display toggle, and in-app documentation.
- **Self-hosted and private** — one Docker Compose stack (Go API, PostgreSQL, React UI) with your data staying on your machine.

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

## How a signal is formed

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

## Under the hood

Signal is a deterministic Go engine shared by live monitoring and backtesting, backed by PostgreSQL and a React dashboard.

- **Resilient market data** — a WebSocket per exchange/pair with reconnect and backoff, heartbeat handling and REST gap recovery. Exchange outages postpone evaluation; candles are never interpolated.
- **One authoritative price** — a single latest-price row per exchange+symbol feeds every panel and the real-time exit evaluator, with monotonic ordering, staleness detection and recovery across restarts. Confirmed candle data stays separate from the continuous price.
- **Consistent refresh** — one manual refresh runs a single backend cycle shared by all sections; every stream in the report carries the same update id.
- **Deterministic replay** — the same algorithm and indicator state machine drive live evaluation and backtests, so a historical window is evaluated with the same code path.

### Forward-only startup

Startup follows a fixed sequence, and no signal can be produced before it finishes:

1. Load the live config and initialize the stream manager.
2. Open the exchange WebSocket connections.
3. Fetch historical closed candles and synchronize the latest confirmed candle and current price.
4. Warm the indicators with up to `WARMUP_CANDLES` closed candles — RSI, Heikin Ashi, moving averages, CT Volume and every rolling calculation. These candles are **never** passed through the signal state machine.
5. Draw the signal-generation boundary (`ready time − SIGNAL_BOUNDARY_SKEW`, default 2 s) and persist the session: session id, initialization timestamp, signal start timestamp, last processed candle per symbol/timeframe, and readiness.
6. Mark the engine ready and evaluate only later market events.

A closed candle is evaluated only when it closes at or after the boundary, so the candle that was already in progress during startup is not signalled. Intrabar events (Extreme Exit Sensitivity) are only considered after the boundary and each is applied once.

On a restart the engine rebuilds indicator state from history, adopts the persisted open trade with its lifecycle intact, and resumes from a new boundary: the same signal, entry or exit is never recorded twice, and an active trade is never discarded.

`GET /api/v1/live/session` reports the boundary, the phase and first eligible candle of every stream, and any recovered trade. Signals carry `generationMode: "forward"` with their `sessionId`; rows recorded before this policy are marked `legacy` and stay available through `scope=legacy`.

See [`docs/FORWARD_ONLY.md`](docs/FORWARD_ONLY.md) for the exact sequence, the boundary rules, recovery behaviour and the tests that lock them in.

### Calculation modes

| Mode | `dataMode` | Evaluates |
| --- | --- | --- |
| Candle Close (default) | `candle_close` | Confirmed, closed candles only. |
| Real-Time | `realtime` | The still-forming candle plus the latest trade price, recalculated on every tick. |

Both modes keep confirmed and provisional state separate: provisional values are always derived from the confirmed baseline, so repeated recalculation is idempotent and a candle close advances state exactly once. Switch modes in **Settings → Strategy → Model evaluation**. See [`docs/CALCULATION_MODES.md`](docs/CALCULATION_MODES.md).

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
│  ├─ live stream manager      │  exchanges × pairs × 3 timeframes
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
docs/                    algorithm, assumptions, API, calculation modes, release notes
docker-compose.yml       db + backend + frontend
heikin ashi rsi oscillator Source.txt   reference TradingView Pine source
ct volume indicator Source.txt          reference TradingView Pine source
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
| Warm-up candles | `1000` | `WARMUP_CANDLES` (min 200); indicator initialization only, never signalled |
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

## Documentation

- [`docs/ALGORITHM.md`](docs/ALGORITHM.md) — indicator math, state table and rules
- [`docs/ASSUMPTIONS.md`](docs/ASSUMPTIONS.md) — documented interpretations of the Pine sources
- [`docs/CALCULATION_MODES.md`](docs/CALCULATION_MODES.md) — candle-close vs real-time mode
- [`docs/FORWARD_ONLY.md`](docs/FORWARD_ONLY.md) — boundary rules and restart recovery
- [`docs/RELEASE_1.5.0.md`](docs/RELEASE_1.5.0.md) — extreme exits, parallel setups, simulated real-time backtests
- [`docs/CHANGELOG.md`](docs/CHANGELOG.md) — full version history
- [`docs/API.md`](docs/API.md) — request/response examples

---

## Notes & limitations

- Signal generation only; no order execution, wallets or exchange API keys.
- Funding, slippage, borrow and spread costs are not modelled.
- Only **closed** candles confirm entries, exits and invalidation. The forming candle is shown for context and can raise a **provisional exit alert**; it never confirms a regular exit. The one exception is an `extreme` exit, which intentionally evaluates the latest market price intrabar and records the exit once.
- The latest market price (WebSocket/restored) and the last confirmed candle are deliberately distinct. Stale prices are labelled and never overwrite newer rows.
- Exchange outages postpone evaluation; candles are never interpolated. WebSocket clients reconnect with backoff and the engine recovers gaps over REST.
- Data is public market OHLCV from each exchange. Rate limits are respected with paging and polling intervals.
- Real-time backtests are simulated as intrabar paths and reported with `fidelity: simulated`.

## License

MIT — see [`LICENSE`](LICENSE) if present in your checkout. Provided for research and educational use.
