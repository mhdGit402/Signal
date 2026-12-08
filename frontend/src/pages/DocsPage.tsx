import { useEffect, useState, type ReactNode } from 'react'
import {
  AlertTriangle,
  ArrowRight,
  Binary,
  BookOpen,
  Database,
  GitBranch,
  Layers,
  ShieldCheck,
  Terminal,
} from 'lucide-react'
import { cn } from '@/lib/cn'
import { Badge, Card, CardBody, CardHeader, SectionTitle } from '@/components/ui'

const sections = [
  { id: 'overview', label: 'Overview' },
  { id: 'indicators', label: 'Indicator math' },
  { id: 'state-machine', label: 'State machine' },
  { id: 'sensitivity', label: 'Entry & exit sensitivity' },
  { id: 'backtesting', label: 'Backtesting' },
  { id: 'live', label: 'Live engine' },
  { id: 'api', label: 'API & WebSocket' },
  { id: 'assumptions', label: 'Assumptions' },
]

function Section({
  id,
  title,
  icon,
  children,
}: {
  id: string
  title: string
  icon: ReactNode
  children: ReactNode
}) {
  return (
    <Card id={id} className="scroll-mt-24">
      <CardHeader title={<span className="flex items-center gap-2">{icon}{title}</span>} />
      <CardBody className="space-y-3 text-sm leading-relaxed text-slate-300">{children}</CardBody>
    </Card>
  )
}

function Formula({ children }: { children: ReactNode }) {
  return (
    <pre className="overflow-x-auto rounded-xl border border-white/[0.07] bg-base-950/70 p-3 font-mono text-[12px] leading-relaxed text-slate-300">
      {children}
    </pre>
  )
}

function Endpoint({ method, path, description }: { method: string; path: string; description: string }) {
  return (
    <div className="flex flex-wrap items-baseline gap-2 border-b border-white/[0.04] py-2 last:border-0">
      <span className="w-16 shrink-0 font-mono text-[10px] font-bold uppercase text-accent-400">{method}</span>
      <code className="font-mono text-xs text-slate-200">{path}</code>
      <span className="ml-auto text-right text-[11px] text-slate-500">{description}</span>
    </div>
  )
}

export function DocsPage() {
  const [active, setActive] = useState('overview')

  useEffect(() => {
    const observer = new IntersectionObserver(
      (entries) => {
        const visible = entries
          .filter((entry) => entry.isIntersecting)
          .sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top)
        if (visible[0]?.target.id) setActive(visible[0].target.id)
      },
      { rootMargin: '-120px 0px -60% 0px', threshold: 0 },
    )
    sections.forEach((section) => {
      const element = document.getElementById(section.id)
      if (element) observer.observe(element)
    })
    return () => observer.disconnect()
  }, [])

  return (
    <>
      <SectionTitle
        title="Documentation"
        subtitle="How the HARSI × CT Volume engine detects, confirms, sizes and exits setups."
        action={<Badge tone="accent" dot>v1.2.0</Badge>}
      />

      <div className="grid gap-4 xl:grid-cols-[200px_1fr]">
        <nav className="hidden xl:block">
          <div className="sticky top-24 space-y-1">
            <div className="mb-2 px-3 text-[10px] font-semibold uppercase tracking-[0.12em] text-slate-600">On this page</div>
            {sections.map((section) => (
              <a
                key={section.id}
                href={`#${section.id}`}
                className={cn(
                  'block rounded-lg px-3 py-1.5 text-xs transition',
                  active === section.id
                    ? 'bg-accent-500/10 font-semibold text-accent-400'
                    : 'text-slate-500 hover:bg-white/[0.04] hover:text-slate-300',
                )}
              >
                {section.label}
              </a>
            ))}
          </div>
        </nav>

        <div className="space-y-4">
          <Section id="overview" title="Overview" icon={<BookOpen className="h-4 w-4 text-accent-400" />}>
            <p>
              Signal is a deterministic signal engine that combines two TradingView studies — a Heikin-Ashi RSI
              oscillator and a CT Volume candle model — with a strict confirmation state machine. Live streams from
              Binance, Bybit and OKX feed the same engine that powers historical backtests.
            </p>
            <div className="grid gap-3 sm:grid-cols-3">
              {[
                ['Deterministic', 'Same candles in, same signals out. No random sampling, no future data.'],
                ['Auditable', 'Every transition is persisted with the candle, price and oscillator value.'],
                ['Reproducible', 'Live and backtest share one algorithm implementation and one config fingerprint.'],
              ].map(([title, body]) => (
                <div key={title} className="rounded-xl border border-white/[0.06] bg-white/[0.02] p-3">
                  <div className="text-xs font-semibold text-slate-200">{title}</div>
                  <p className="mt-1 text-[11px] leading-relaxed text-slate-500">{body}</p>
                </div>
              ))}
            </div>
            <p className="text-slate-400">
              The platform is read-only by design: it produces signals and simulated trades. It never places orders on
              an exchange.
            </p>
          </Section>

          <Section id="indicators" title="Indicator math" icon={<Binary className="h-4 w-4 text-info" />}>
            <h3 className="font-semibold text-slate-200">1. Heikin-Ashi RSI oscillator (HARSI)</h3>
            <p>
              A standard Wilder RSI is computed separately on <code className="text-slate-200">close</code>,{' '}
              <code className="text-slate-200">high</code> and <code className="text-slate-200">low</code>. Each RSI is
              shifted by −50 to centre it on zero. The Heikin-Ashi candle is then built on the shifted values:
            </p>
            <Formula>{`closeRSI = RSI(close, length) - 50
openRSI  = previous closeRSI          (same value on the first bar)
haClose  = (openRSI + highRSI + lowRSI + closeRSI) / 4
haOpen   = first <smoothing> bars: (openRSI + closeRSI) / 2
           after that:             (prevHaOpen * smoothing + prevHaClose) / (smoothing + 1)`}</Formula>
            <p>
              The HARSI candle is green when <code className="text-slate-200">haClose &gt; haOpen</code> and red
              otherwise (a doji is red). The oscillator value used for extreme detection is{' '}
              <code className="text-slate-200">haClose</code>. The chart also exposes the raw RSI for transparency.
            </p>
            <p className="text-[12px] text-slate-400">
              The RSI uses Pine-style SMA seeding: the first value averages the first <em>length</em> gains/losses, then
              Wilder smoothing is applied. The streaming implementation is unit-tested against a batch reference
              implementation.
            </p>

            <h3 className="mt-4 font-semibold text-slate-200">2. CT Volume candles</h3>
            <p>
              The CT study classifies each candle by body direction — <code className="text-slate-200">close ≥ open</code>{' '}
              is green, otherwise red — and compares volume against a configurable moving average (SMA or EMA) of the
              same length. The platform additionally computes a price EMA with that same length and exposes it as{' '}
              <code className="text-slate-200">priceEma</code>. This field is not present in the Pine source; it is
              required by the entry-confirmation rule and is documented as an explicit extension.
            </p>
            <Formula>{`isUp        = close >= open
volumeMA    = SMA(volume, ctMaLength) | EMA(volume, ctMaLength)
priceEMA    = EMA(close, ctMaLength)
aboveMA     = volume >= volumeMA
priceAbove  = close > priceEMA
priceBelow  = close < priceEMA`}</Formula>
          </Section>

          <Section id="state-machine" title="State machine" icon={<GitBranch className="h-4 w-4 text-accent-400" />}>
            <p>
              A setup is never an immediate trade. It moves through a fixed sequence, and each transition is persisted
              even when the setup later fails.
            </p>
            <div className="overflow-x-auto">
              <table className="w-full min-w-[620px] border-collapse text-xs">
                <thead>
                  <tr className="border-b border-white/[0.06] text-left text-[10px] uppercase tracking-[0.1em] text-slate-500">
                    <th className="py-2 pr-4 font-semibold">State</th>
                    <th className="py-2 pr-4 font-semibold">Trigger</th>
                    <th className="py-2 font-semibold">Next</th>
                  </tr>
                </thead>
                <tbody className="text-slate-300">
                  {[
                    ['IDLE', 'No setup armed', 'EXTREME_DETECTED'],
                    ['EXTREME_DETECTED', 'Oscillator enters the extreme band', 'REVERSAL_DETECTED / INVALIDATED'],
                    ['REVERSAL_DETECTED', 'HARSI candle flips against the extreme', 'WAITING_ENTRY_CONFIRMATION'],
                    ['WAITING_ENTRY_CONFIRMATION', 'CT colour + price beyond EMA', 'ENTRY_CONFIRMED'],
                    ['WAITING_EXIT_EXTREME', 'Oscillator reaches the opposite extreme', 'EXIT_REVERSAL_DETECTED'],
                    ['EXIT_REVERSAL_DETECTED', 'HARSI candle flips toward the trade side', 'COMPLETED'],
                    ['INVALIDATED', 'Opposite extreme before confirmation', 'terminal (kept forever)'],
                  ].map(([state, trigger, next]) => (
                    <tr key={state} className="border-b border-white/[0.04] last:border-0">
                      <td className="py-2 pr-4 font-mono text-[11px] text-accent-400">{state}</td>
                      <td className="py-2 pr-4">{trigger}</td>
                      <td className="py-2 text-slate-500">{next}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <p>
              <strong className="text-slate-200">Same-candle rule.</strong> The extreme, reversal and entry confirmation
              may all complete on one closed candle; if the confirmation conditions are met, the entry is taken at that
              candle&apos;s close. The exit reversal may <em>not</em> complete on the same candle that first reaches the
              exit extreme — the engine always waits for the next candle.
            </p>
            <p>
              <strong className="text-slate-200">Invalidation.</strong> If the oscillator reaches the opposite extreme
              before entry confirmation, the setup is marked <code className="text-slate-200">INVALIDATED</code> with the
              reason persisted. It is never deleted, and the opposite extreme immediately arms a new setup.
            </p>
          </Section>

          <Section id="sensitivity" title="Entry & exit sensitivity" icon={<Layers className="h-4 w-4 text-warn" />}>
            <div className="grid gap-3 sm:grid-cols-3">
              <div className="rounded-xl border border-white/[0.07] bg-white/[0.02] p-3">
                <div className="flex items-center gap-2 text-xs font-semibold text-slate-200">
                  <span className="h-1.5 w-1.5 rounded-full bg-accent-400" /> Entry — regular
                </div>
                <p className="mt-1 text-[11px] leading-relaxed text-slate-500">
                  Arms a SHORT when the oscillator <em>enters</em> the upper band (default +20 to +30), and a LONG when
                  it enters the lower band (−30 to −20). A jump straight through the band without entering it does not
                  arm a setup.
                </p>
              </div>
              <div className="rounded-xl border border-white/[0.07] bg-white/[0.02] p-3">
                <div className="flex items-center gap-2 text-xs font-semibold text-slate-200">
                  <span className="h-1.5 w-1.5 rounded-full bg-warn" /> Entry — high
                </div>
                <p className="mt-1 text-[11px] leading-relaxed text-slate-500">
                  Arms a setup only on a complete cross beyond the outer threshold: above +30 for a SHORT, below −30 for
                  a LONG. Touching exactly ±30 does not qualify.
                </p>
              </div>
              <div className="rounded-xl border border-white/[0.07] bg-white/[0.02] p-3">
                <div className="flex items-center gap-2 text-xs font-semibold text-slate-200">
                  <span className="h-1.5 w-1.5 rounded-full bg-info" /> Exit — regular / extreme
                </div>
                <p className="mt-1 text-[11px] leading-relaxed text-slate-500">
                  Regular waits for the opposite extreme followed by a reverted-colour closed candle. Extreme closes on
                  the first opposite-extreme touch — live price is checked intrabar and the exit is recorded exactly
                  once.
                </p>
              </div>
            </div>
            <p className="text-slate-400">
              Entry and exit sensitivity are independent settings, persisted per signal and per backtest trade. Changing
              one never alters the other, and entry conditions are never relaxed by the exit rule.
            </p>
          </Section>

          <Section id="backtesting" title="Backtesting" icon={<Database className="h-4 w-4 text-info" />}>
            <p>
              The backtester pages history from the exchange adapter, prepends a warm-up window so every indicator is
              fully seeded, then replays candles strictly in ascending close order. A candle is only visible to the
              engine after its close time; there is no path by which future data can influence an earlier decision.
            </p>
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="rounded-xl border border-white/[0.06] bg-white/[0.02] p-3">
                <div className="text-xs font-semibold text-slate-200">Position sizing</div>
                <Formula>{`margin    = current capital
notional  = margin * leverage
quantity  = notional / entryPrice
grossPnl  = (exit - entry) * quantity   (LONG)
          = (entry - exit) * quantity   (SHORT)
fees      = (qty*entry + qty*exit) * feeRate
netPnl    = grossPnl - fees`}</Formula>
              </div>
              <div className="rounded-xl border border-white/[0.06] bg-white/[0.02] p-3">
                <div className="text-xs font-semibold text-slate-200">Accounting</div>
                <ul className="mt-1 space-y-1 text-[11px] leading-relaxed text-slate-500">
                  <li>• Compound: each trade uses the full current capital as margin.</li>
                  <li>• Independent: each trade receives the same initial capital and the run continues after losers.</li>
                  <li>• Fees are charged on both entry and exit notional.</li>
                  <li>• Compounding stops at liquidation/capital exhaustion; independent aggregates all trades.</li>
                  <li>• An open position is force-closed at the final candle (END_OF_PERIOD).</li>
                  <li>• Equity curve, max drawdown and every trade are persisted.</li>
                </ul>
              </div>
            </div>
            <p className="text-slate-400">
              The backtest config is snapshotted into each run, so editing the preset later never rewrites history.
            </p>
          </Section>

          <Section id="live" title="Live engine" icon={<Terminal className="h-4 w-4 text-accent-400" />}>
            <p>
              Three exchanges × the configured symbol set × three timeframes produce the live stream grid. Each stream
              opens a resilient exchange WebSocket for continuous prices and confirmed candles, recovers gaps over REST,
              then evaluates the shared indicators without waiting for a page refresh. Snapshots are cached and pushed
              over WebSocket as they change.
            </p>
            <ul className="list-disc space-y-1 pl-5 text-[13px] text-slate-400">
              <li>Closed candles drive entries, regular exits and invalidation.</li>
              <li>The forming candle can raise a provisional exit alert, clearly labelled as unconfirmed.</li>
              <li>
                With extreme exit sensitivity, the forming candle is previewed with the latest canonical price and an
                opposite-extreme touch closes the trade once, intrabar.
              </li>
              <li>A single authoritative price per exchange+symbol feeds every panel; stale/out-of-order prices are rejected.</li>
              <li>Signals and events are upserted idempotently with a config fingerprint.</li>
              <li>The last 24 hours of signals are included in each stream snapshot.</li>
              <li>Reconnects are automatic with backoff; the UI refetches a full snapshot on reconnect.</li>
            </ul>
          </Section>

          <Section id="api" title="API & WebSocket" icon={<Terminal className="h-4 w-4 text-info" />}>
            <p>
              REST is served under <code className="text-slate-200">/api/v1</code> and documented by an embedded OpenAPI
              spec at <code className="text-slate-200">/api/v1/openapi.yaml</code>. Swagger UI is available on the backend
              at <code className="text-slate-200">/docs</code>.
            </p>
            <div className="rounded-xl border border-white/[0.06] bg-white/[0.02] px-3 py-1">
              <Endpoint method="GET" path="/api/v1/health" description="service + database status" />
              <Endpoint method="GET" path="/api/v1/exchanges" description="registered exchanges" />
              <Endpoint method="PATCH" path="/api/v1/exchanges/:code" description="enable / disable" />
              <Endpoint method="GET" path="/api/v1/markets" description="trading pairs" />
              <Endpoint method="GET" path="/api/v1/candles" description="recent candles" />
              <Endpoint method="GET" path="/api/v1/algorithm/config" description="live config" />
              <Endpoint method="PUT" path="/api/v1/algorithm/config" description="update live config" />
              <Endpoint method="GET" path="/api/v1/live/status" description="stream health" />
              <Endpoint method="GET" path="/api/v1/live/snapshots" description="all stream snapshots" />
              <Endpoint method="GET" path="/api/v1/live/markets" description="canonical latest prices" />
              <Endpoint method="POST" path="/api/v1/live/refresh" description="one shared refresh cycle" />
              <Endpoint method="GET" path="/api/v1/signals" description="filtered history" />
              <Endpoint method="GET" path="/api/v1/signals/summary" description="filtered summary" />
              <Endpoint method="GET" path="/api/v1/signals/active" description="open setups" />
              <Endpoint method="GET" path="/api/v1/signals/:id" description="signal + events" />
              <Endpoint method="GET" path="/api/v1/backtests/config" description="preset" />
              <Endpoint method="PUT" path="/api/v1/backtests/config" description="save preset" />
              <Endpoint method="POST" path="/api/v1/backtests" description="queue a run" />
              <Endpoint method="GET" path="/api/v1/backtests" description="list runs" />
              <Endpoint method="GET" path="/api/v1/backtests/:id" description="run detail" />
              <Endpoint method="GET" path="/api/v1/backtests/:id/trades" description="persisted trades" />
            </div>
            <p>
              WebSocket clients connect to <code className="text-slate-200">/ws/v1/signals</code> with optional{' '}
              <code className="text-slate-200">exchange</code>, <code className="text-slate-200">symbol</code> and{' '}
              <code className="text-slate-200">timeframe</code> query filters. Envelopes are typed{' '}
              <code className="text-slate-200">snapshot</code>, <code className="text-slate-200">signal</code>,{' '}
              <code className="text-slate-200">exit_pending</code>, <code className="text-slate-200">refresh</code> or{' '}
              <code className="text-slate-200">error</code>. Every message carries a UTC timestamp; the UI converts it to
              the selected local/UTC display mode.
            </p>
            <Formula>{`{
  "type": "signal",
  "exchange": "binance",
  "symbol": "BTCUSDT",
  "timeframe": "1m",
  "data": { ...signal... },
  "timestamp": "2026-01-01T00:01:00Z"
}`}</Formula>
          </Section>

          <Section id="assumptions" title="Assumptions" icon={<AlertTriangle className="h-4 w-4 text-warn" />}>
            <ul className="list-disc space-y-2 pl-5 text-[13px] text-slate-400">
              <li>
                The HARSI source does not define its oscillator export, so the HARSI candle <strong>close</strong> is
                used for extreme detection, with colour from <code>close &gt; open</code>. A doji is red.
              </li>
              <li>
                The CT Volume source only defines volume MA and body colour. A price EMA of the same length is added to
                implement the required entry confirmation (&quot;price beyond the EMA&quot;) and is exposed in the UI/API.
              </li>
              <li>
                The specification says price must be &quot;above&quot; the EMA for both directions. For SHORT setups the
                platform requires price to be <strong>below</strong> the EMA, for directional consistency. This is the
                only place where the literal text is intentionally interpreted.
              </li>
              <li>
                Project defaults are RSI 10 / smoothing 5 / CT MA 30, overriding the Pine source defaults of 14 / 1 / 20.
              </li>
              <li>
                Regular entry sensitivity requires <em>entering</em> the band; an oscillator that merely exceeds 30 does
                not arm a regular setup. Exit sensitivity is configured separately and never changes entry conditions.
              </li>
              <li>
                The exit reversal may not complete on the same candle as the exit extreme; the next candle must confirm.
              </li>
              <li>
                Exchange OHLCV is used as-is. Gaps or outages can postpone evaluation; the engine never interpolates or
                invents candles.
              </li>
              <li>
                Fees are applied symmetrically and PnL is net of fees. Funding, slippage and borrow costs are not
                modelled in V1.
              </li>
            </ul>
            <div className="mt-2 flex items-start gap-2 rounded-xl border border-accent-500/20 bg-accent-500/[0.05] p-3 text-[12px] text-slate-400">
              <ShieldCheck className="mt-0.5 h-4 w-4 shrink-0 text-accent-400" />
              <span>
                Signal is an analysis tool, not financial advice. Simulated results are not indicative of future
                performance.
              </span>
            </div>
            <div className="flex items-center gap-1 text-[11px] text-slate-500">
              See the source files <code className="text-slate-400">docs/ALGORITHM.md</code> and{' '}
              <code className="text-slate-400">docs/ASSUMPTIONS.md</code> in the repository
              <ArrowRight className="h-3 w-3" />
            </div>
          </Section>
        </div>
      </div>
    </>
  )
}
