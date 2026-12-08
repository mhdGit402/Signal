import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import {
  AlertTriangle,
  ArrowDownRight,
  ArrowUpRight,
  ChevronRight,
  Gauge,
  RefreshCw,
  ShieldCheck,
  Timer,
  Wifi,
  WifiOff,
  Zap,
} from 'lucide-react'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import {
  directionTone,
  fmtCompact,
  fmtDateTime,
  fmtNumber,
  fmtPct,
  fmtPrice,
  fmtSigned,
  pnlTone,
  statusTone,
  timeAgo,
  titleCase,
} from '@/lib/format'
import type {
  EngineSession,
  LiveConfig,
  LiveSnapshot,
  RefreshReport,
  Signal,
  Timeframe,
  WsEnvelope,
} from '@/lib/types'
import { useSignalSocket, type SocketStatus } from '@/hooks/useSignalSocket'
import { IndicatorPanel } from '@/components/IndicatorPanel'
import { PriceChart } from '@/components/PriceChart'
import { SignalTable } from '@/components/SignalTable'
import { StateMachine } from '@/components/StateMachine'
import { DevelopingSetupsPanel } from '@/components/DevelopingSetupsPanel'
import { Badge, Button, Card, CardBody, CardHeader, EmptyState, Select, SectionTitle, Spinner } from '@/components/ui'

const EXCHANGES = ['binance', 'bybit', 'okx'] as const
const TIMEFRAMES: Timeframe[] = ['1m', '5m', '15m']
// Only used when the trading-pair registry is still empty (first paint).
const FALLBACK_SYMBOLS = ['BTCUSDT', 'SOLUSDT']
const OPEN_STATUSES = new Set([
  'EXTREME_DETECTED',
  'WAITING_REVERSAL',
  'WAITING_CONFIRMATION',
  'CONFIRMED',
  'ACTIVE',
])
const NIL_UUID = '00000000-0000-0000-0000-000000000000'

interface FeedItem {
  id: string
  type: string
  exchange: string
  symbol: string
  timeframe: string
  label: string
  detail?: string
  time: string
  signal?: Signal
}

function keyOf(exchange: string, symbol: string, timeframe: string) {
  return `${exchange}|${symbol}|${timeframe}`
}

function mergeSnapshots(previous: Record<string, LiveSnapshot>, incoming: LiveSnapshot[]) {
  const next = { ...previous }
  for (const snapshot of incoming) {
    const key = keyOf(snapshot.exchange, snapshot.symbol, snapshot.timeframe)
    const existing = next[key]
    if (!existing || new Date(snapshot.updatedAt).getTime() >= new Date(existing.updatedAt).getTime()) {
      next[key] = snapshot
    }
  }
  return next
}

function socketTone(status: SocketStatus) {
  if (status === 'open') return 'accent' as const
  if (status === 'connecting') return 'warn' as const
  return 'bear' as const
}

export function LivePage() {
  const navigate = useNavigate()
  const [snapshots, setSnapshots] = useState<Record<string, LiveSnapshot>>({})
  const [config, setConfig] = useState<LiveConfig | null>(null)
  const [exchange, setExchange] = useState('binance')
  const [symbol, setSymbol] = useState('BTCUSDT')
  const [timeframe, setTimeframe] = useState<Timeframe>('1m')
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)
  const [error, setError] = useState('')
  const [feed, setFeed] = useState<FeedItem[]>([])
  const [lastRefresh, setLastRefresh] = useState<RefreshReport | null>(null)
  const [registrySymbols, setRegistrySymbols] = useState<string[]>([])
  const [session, setSession] = useState<EngineSession | null>(null)
  const refreshGuard = useRef(false)
  const initialized = useRef(false)

  const applySnapshots = useCallback((incoming: LiveSnapshot[]) => {
    setSnapshots((previous) => mergeSnapshots(previous, incoming))
  }, [])

  // One application-wide refresh cycle: the backend validates prices, recalculates
  // live values, updates the engine and persists state before returning the same
  // snapshot set every section renders from.
  const runRefresh = useCallback(async () => {
    if (refreshGuard.current) return
    refreshGuard.current = true
    setRefreshing(true)
    try {
      const response = await api.refreshLive()
      const payload = response.data
      applySnapshots(payload.snapshots)
      setLastRefresh(payload.report)
      if (payload.report.errors?.length) {
        setError(`Refresh completed with ${payload.report.errors.length} stream error(s): ${payload.report.errors[0]}`)
      } else {
        setError('')
      }
    } catch (err) {
      // A failed refresh must never overwrite the last valid data.
      setError(err instanceof Error ? err.message : 'Refresh failed')
    } finally {
      refreshGuard.current = false
      setRefreshing(false)
      setLoading(false)
    }
  }, [applySnapshots])

  useEffect(() => {
    let active = true
    Promise.all([api.liveSnapshots(), api.getLiveConfig(), api.markets(), api.liveSession()])
      .then(([snapshotResponse, configResponse, marketResponse, sessionResponse]) => {
        if (!active) return
        applySnapshots(snapshotResponse.data)
        setSession(sessionResponse.data)
        setConfig(configResponse.data)
        setRegistrySymbols(marketResponse.data.map((item) => item.symbol))
        if (!initialized.current) {
          initialized.current = true
          setExchange(configResponse.data.exchange || 'binance')
          setSymbol(configResponse.data.symbol || 'BTCUSDT')
          setTimeframe(configResponse.data.timeframes?.[0] || '1m')
        }
      })
      .catch((err: unknown) => {
        if (!active) return
        setError(err instanceof Error ? err.message : 'Failed to load live data')
      })
      .finally(() => {
        if (active) setLoading(false)
      })
    return () => {
      active = false
    }
  }, [applySnapshots])

  useEffect(() => {
    const timer = window.setInterval(() => {
      api
        .liveSession()
        .then((response) => setSession(response.data))
        .catch(() => {
          // Boundary state is informational; keep the last good value.
        })
    }, 15000)
    return () => window.clearInterval(timer)
  }, [])

  const onMessage = useCallback((message: WsEnvelope) => {
    if (message.type === 'refresh' && message.data) {
      const payload = message.data as { report?: RefreshReport; snapshots?: LiveSnapshot[] }
      if (payload.snapshots) applySnapshots(payload.snapshots)
      if (payload.report) setLastRefresh(payload.report)
      return
    }
    if (message.type === 'snapshot' && message.data) {
      const snapshot = message.data as LiveSnapshot
      setSnapshots((previous) => ({
        ...previous,
        [keyOf(snapshot.exchange, snapshot.symbol, snapshot.timeframe)]: snapshot,
      }))
      return
    }
    if (message.type === 'signal' && message.data) {
      const signal = message.data as Signal
      const item: FeedItem = {
        id: `${signal.id}-${Date.now()}`,
        type: 'signal',
        exchange: signal.exchange,
        symbol: signal.symbol,
        timeframe: signal.timeframe,
        label: `${signal.direction} ${titleCase(signal.status)}`,
        detail: `Extreme ${fmtSigned(signal.extremeValue)} · entry ${signal.entrySensitivity} · exit ${signal.exitSensitivity}`,
        time: message.timestamp,
        signal,
      }
      setFeed((previous) => [item, ...previous].slice(0, 12))
      return
    }
    if (message.type === 'exit_pending') {
      const payload = message.data as { signal?: Signal; pending?: { message?: string } } | undefined
      const signal = payload?.signal
      setFeed((previous) =>
        [
          {
            id: `exit-${Date.now()}`,
            type: 'exit_pending',
            exchange: message.exchange || '',
            symbol: message.symbol || '',
            timeframe: message.timeframe || '',
            label: 'Potential exit confirmation',
            detail: payload?.pending?.message || 'Waiting for the live candle to close.',
            time: message.timestamp,
            signal,
          },
          ...previous,
        ].slice(0, 12),
      )
      return
    }
    if (message.type === 'error') {
      const data = message.data as { message?: string } | undefined
      setFeed((previous) =>
        [
          {
            id: `error-${Date.now()}`,
            type: 'error',
            exchange: message.exchange || '',
            symbol: message.symbol || '',
            timeframe: message.timeframe || '',
            label: 'Stream error',
            detail: data?.message,
            time: message.timestamp,
          },
          ...previous,
        ].slice(0, 12),
      )
    }
  }, [])

  const socketStatus = useSignalSocket(onMessage)

  const snapshotKey = keyOf(exchange, symbol, timeframe)
  const snapshot = snapshots[snapshotKey]
  const allSnapshots = useMemo(() => Object.values(snapshots), [snapshots])
  // The trading-pair registry is authoritative. Snapshots and the active
  // config are merged in so a newly-added symbol never disappears mid-stream.
  const symbols = useMemo(() => {
    const set = new Set<string>()
    registrySymbols.forEach((item) => set.add(item))
    allSnapshots.forEach((item) => set.add(item.symbol))
    if (config?.symbol) set.add(config.symbol)
    if (set.size === 0) FALLBACK_SYMBOLS.forEach((item) => set.add(item))
    return Array.from(set).sort()
  }, [allSnapshots, config, registrySymbols])

  const availableExchanges = useMemo(() => {
    const set = new Set<string>(EXCHANGES)
    allSnapshots.forEach((item) => set.add(item.exchange))
    return EXCHANGES.filter((item) => set.has(item))
  }, [allSnapshots])

  const openSignals = useMemo(() => {
    const map = new Map<string, Signal>()
    allSnapshots.forEach((item) => {
      // A stream with no signal in the window publishes an empty list, but the
      // snapshot is also merged from cached and websocket payloads, so the
      // array is treated as optional here.
      ;(item.recentSignals ?? []).forEach((signal) => {
        if (OPEN_STATUSES.has(signal.status)) {
          map.set(signal.id, signal)
        }
      })
    })
    return Array.from(map.values()).sort(
      (a, b) => new Date(b.updatedAt).getTime() - new Date(a.updatedAt).getTime(),
    )
  }, [allSnapshots])

  const exitAlerts = allSnapshots.filter((item) => item.exitPending)

  const selectStream = (item: { exchange: string; symbol: string; timeframe: string }) => {
    setExchange(item.exchange)
    setSymbol(item.symbol)
    setTimeframe(item.timeframe as Timeframe)
  }

  const handleSelectSignal = (signal: Signal) => {
    if (!signal.id || signal.id === NIL_UUID) {
      selectStream(signal)
      return
    }
    navigate(`/signals/${signal.id}`)
  }

  if (loading) {
    return (
      <div className="flex h-[50vh] items-center justify-center gap-3 text-sm text-slate-400">
        <Spinner className="h-5 w-5" /> Connecting to the live engine…
      </div>
    )
  }

  const indicators = snapshot?.indicators
  const trade = snapshot?.active

  return (
    <>
      <SectionTitle
        title="Live signals"
        subtitle="Forward-only generation: historical candles warm the indicators, and signals are only evaluated from market events after the engine became ready."
        action={
          <div className="flex flex-wrap items-center gap-2">
            {session && (
              <Badge tone={session.status === 'ready' ? 'accent' : 'warn'} dot>
                {session.status === 'ready'
                  ? `ready · ${session.readyCount}/${session.count} streams`
                  : session.status}
              </Badge>
            )}
            <Badge tone={socketTone(socketStatus)} dot>
              WS {socketStatus}
            </Badge>
            {snapshot && (
              <Badge tone={snapshot.marketStale ? 'warn' : 'neutral'} dot>
                {snapshot.marketStale ? 'stale price' : 'live price'}
              </Badge>
            )}
            <Button
              variant="primary"
              size="sm"
              onClick={runRefresh}
              loading={refreshing}
              disabled={refreshing}
              aria-label="Refresh all live data"
            >
              <RefreshCw className={cn('h-3.5 w-3.5', refreshing && 'animate-spin')} /> Refresh all
            </Button>
          </div>
        }
      />

      {error && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-bear/25 bg-bear/[0.07] px-4 py-3 text-sm text-bear">
          <span className="min-w-0 break-words">{error}</span>
          <Button variant="outline" size="sm" onClick={runRefresh} loading={refreshing}>
            Retry
          </Button>
        </div>
      )}

      {lastRefresh && (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-slate-500">
          <span>
            Last full refresh {timeAgo(lastRefresh.completedAt)} · {lastRefresh.durationMs}ms ·{' '}
            {lastRefresh.streams?.length ?? 0} streams
          </span>
          <span className="font-mono text-slate-600">cycle {lastRefresh.updateId?.slice(0, 8)}</span>
          {lastRefresh.errors?.length > 0 && <span className="text-warn">{lastRefresh.errors.length} error(s)</span>}
        </div>
      )}

      {exitAlerts.map((alert) => (
        <div
          key={keyOf(alert.exchange, alert.symbol, alert.timeframe)}
          className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-warn/30 bg-warn/[0.08] px-4 py-3"
        >
          <div className="flex items-start gap-3">
            <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-warn" />
            <div>
              <p className="text-sm font-semibold text-warn">
                Potential exit on {alert.symbol} {alert.timeframe} · {alert.exchange}
              </p>
              <p className="mt-0.5 text-xs text-warn/80">{alert.exitPending?.message}</p>
            </div>
          </div>
          <Button
            variant="outline"
            size="sm"
            onClick={() => selectStream({ exchange: alert.exchange, symbol: alert.symbol, timeframe: alert.timeframe })}
          >
            Inspect
          </Button>
        </div>
      ))}

      <Card className="p-3">
        <div className="flex flex-wrap items-center gap-3">
          <div className="flex items-center gap-1 rounded-xl bg-white/[0.04] p-1">
            {availableExchanges.map((code) => (
              <button
                key={code}
                onClick={() => setExchange(code)}
                className={cn(
                  'rounded-lg px-3 py-1.5 text-xs font-semibold uppercase tracking-wide transition',
                  exchange === code ? 'bg-accent-500/15 text-accent-400' : 'text-slate-500 hover:text-slate-300',
                )}
              >
                {code}
              </button>
            ))}
          </div>
          <div className="flex items-center gap-1 rounded-xl bg-white/[0.04] p-1">
            {TIMEFRAMES.map((tf) => (
              <button
                key={tf}
                onClick={() => setTimeframe(tf)}
                className={cn(
                  'rounded-lg px-3 py-1.5 text-xs font-semibold transition',
                  timeframe === tf ? 'bg-accent-500/15 text-accent-400' : 'text-slate-500 hover:text-slate-300',
                )}
              >
                {tf}
              </button>
            ))}
          </div>
          <div className="w-36">
            <Select value={symbol} onChange={(event) => setSymbol(event.target.value)} className="h-9">
              {symbols.map((item) => (
                <option key={item} value={item}>
                  {item}
                </option>
              ))}
            </Select>
          </div>
          <div className="ml-auto flex items-center gap-3 text-[11px] text-slate-500">
            <span className="flex items-center gap-1.5">
              <span className={cn('h-1.5 w-1.5 rounded-full', snapshot ? 'bg-accent-400' : 'bg-slate-600')} />
              {snapshot ? `updated ${timeAgo(snapshot.updatedAt)}` : 'waiting for stream'}
            </span>
            <span className="hidden sm:inline">{allSnapshots.length} streams online</span>
          </div>
        </div>
      </Card>

      {!snapshot ? (
        <Card>
          <CardBody>
            <EmptyState
              title="Stream warming up"
              description={`${exchange.toUpperCase()} · ${symbol} · ${timeframe} has not produced a closed-candle snapshot yet. The engine fetches recent history on startup, so this usually takes a few seconds.`}
              icon={<Timer className="h-8 w-8" />}
              action={
                <Button variant="secondary" size="sm" onClick={runRefresh} loading={refreshing}>
                  Retry now
                </Button>
              }
            />
          </CardBody>
        </Card>
      ) : (
        <>
          <div className="grid gap-4 lg:grid-cols-4">
            <Card className="lg:col-span-2">
              <CardBody className="flex flex-wrap items-end justify-between gap-4">
                <div>
                  <div className="flex items-center gap-2 text-[11px] font-semibold uppercase tracking-[0.12em] text-slate-500">
                    <span className="uppercase">{snapshot.exchange}</span>
                    <ChevronRight className="h-3 w-3" />
                    <span>{snapshot.symbol}</span>
                    <ChevronRight className="h-3 w-3" />
                    <span>{snapshot.timeframe}</span>
                  </div>
                  <div className="mt-1.5 flex items-end gap-3">
                    <span className="font-mono text-4xl font-semibold tabular-nums tracking-tight text-white">
                      {fmtPrice(snapshot.price)}
                    </span>
                    <span
                      className={cn(
                        'mb-1 flex items-center gap-1 font-mono text-sm font-semibold',
                        snapshot.change24hPct >= 0 ? 'text-bull' : 'text-bear',
                      )}
                    >
                      {snapshot.change24hPct >= 0 ? <ArrowUpRight className="h-3.5 w-3.5" /> : <ArrowDownRight className="h-3.5 w-3.5" />}
                      {fmtPct(snapshot.change24hPct)}
                    </span>
                  </div>
                  <div className="mt-1 text-[11px] text-slate-500">
                    Market time {fmtDateTime(snapshot.marketTime)} · state{' '}
                    <span className="text-slate-300">{titleCase(snapshot.state)}</span>
                  </div>
                </div>
                <div className="text-right">
                  <div className="text-[10px] font-semibold uppercase tracking-[0.1em] text-slate-600">Engine state</div>
                  <Badge tone={snapshot.state === 'IDLE' ? 'neutral' : 'accent'} className="mt-1">
                    {titleCase(snapshot.state)}
                  </Badge>
                  {snapshot.direction && (
                    <div className="mt-2">
                      <Badge tone={directionTone(snapshot.direction)}>{snapshot.direction}</Badge>
                    </div>
                  )}
                  <div className="mt-3 border-t border-white/[0.06] pt-2">
                    <div className="text-[10px] font-semibold uppercase tracking-[0.1em] text-slate-600">Canonical price</div>
                    <div className="font-mono text-base font-semibold tabular-nums text-slate-100">{fmtPrice(snapshot.price)}</div>
                    <div className="mt-1 flex items-center justify-end gap-1 text-[10px] uppercase tracking-wide text-slate-500">
                      {snapshot.market?.connected ? (
                        <Wifi className="h-3 w-3 text-accent-400" />
                      ) : (
                        <WifiOff className="h-3 w-3 text-warn" />
                      )}
                      <span className={snapshot.marketStale ? 'text-warn' : undefined}>
                        {snapshot.marketStale ? 'stale' : (snapshot.market?.source ?? 'market')}
                      </span>
                    </div>
                  </div>
                </div>
              </CardBody>
            </Card>
            <Card className="lg:col-span-2">
              <CardBody className="grid grid-cols-2 gap-x-6 gap-y-3 sm:grid-cols-4">
                <Metric label="24h high" value={fmtPrice(snapshot.high24h)} />
                <Metric label="24h low" value={fmtPrice(snapshot.low24h)} />
                <Metric label="24h volume" value={fmtCompact(snapshot.volume24h)} />
                <Metric label="Last close" value={fmtPrice(snapshot.lastClosedCandle?.close)} />
                <Metric label="Candle open" value={fmtPrice(snapshot.lastClosedCandle?.open)} />
                <Metric label="Candle high" value={fmtPrice(snapshot.lastClosedCandle?.high)} />
                <Metric label="Candle low" value={fmtPrice(snapshot.lastClosedCandle?.low)} />
                <Metric label="Candle volume" value={fmtCompact(snapshot.lastClosedCandle?.volume)} />
              </CardBody>
            </Card>
          </div>

          <div className="grid gap-4 xl:grid-cols-3">
            <div className="space-y-4 xl:col-span-2">
              <PriceChart
                exchange={snapshot.exchange}
                symbol={snapshot.symbol}
                timeframe={snapshot.timeframe}
                emaLength={config?.ctMaLength}
              />
              <Card>
                <CardHeader
                  title="State machine"
                  subtitle="Extreme → reversal → CT/EMA confirmation → exit extreme → exit reversal"
                  action={<Badge tone={statusTone(snapshot.current?.status || 'EXTREME_DETECTED')}>{titleCase(snapshot.state)}</Badge>}
                />
                <CardBody className="space-y-4">
                  <StateMachine state={snapshot.state} status={snapshot.current?.status} />
                  <div className="grid gap-3 sm:grid-cols-3">
                    <MiniInfo
                      label="Extreme zone"
                      value={snapshot.current?.extremeZone ?? indicators?.extremeZone ?? '—'}
                      tone={snapshot.current?.extremeZone === 'POSITIVE' ? 'bear' : snapshot.current?.extremeZone === 'NEGATIVE' ? 'bull' : 'neutral'}
                    />
                    <MiniInfo
                      label="Extreme value"
                      value={snapshot.current ? fmtSigned(snapshot.current.extremeValue) : fmtNumber(indicators?.oscillator)}
                    />
                    <MiniInfo
                      label="Reversal"
                      value={snapshot.current?.reversalTime ? fmtDateTime(snapshot.current.reversalTime) : 'Awaiting colour flip'}
                    />
                  </div>
                </CardBody>
              </Card>

              <DevelopingSetupsPanel setups={snapshot.developingSetups ?? []} />

              <Card>
                <CardHeader
                  title="Recent signals on this stream"
                  subtitle="Last 24 hours, newest first"
                  action={
                    <Button variant="ghost" size="sm" onClick={() => navigate('/signals')}>
                      All history <ChevronRight className="h-3.5 w-3.5" />
                    </Button>
                  }
                />
                <SignalTable
                  signals={(snapshot.recentSignals ?? []).slice(0, 8)}
                  onSelect={handleSelectSignal}
                  emptyTitle="No recent setups"
                  emptyDescription="This stream has not produced an extreme in the last 24 hours."
                />
              </Card>
            </div>

            <div className="space-y-4">
              <Card
                className={cn(
                  'overflow-hidden',
                  trade ? (trade.direction === 'LONG' ? 'border-bull/20' : 'border-bear/20') : '',
                )}
              >
                <CardHeader
                  title="Trade plan"
                  subtitle="Capital, leverage and live evaluation"
                  action={trade ? <Badge tone={directionTone(trade.direction)} dot>{trade.direction}</Badge> : <Badge>no position</Badge>}
                />
                <CardBody className="space-y-4">
                  {trade ? (
                    <>
                      <div className="flex items-end justify-between">
                        <div>
                          <div className="text-[10px] font-semibold uppercase tracking-[0.1em] text-slate-600">Unrealized PnL</div>
                          <div
                            className={cn(
                              'font-mono text-2xl font-semibold tabular-nums',
                              pnlTone(trade.unrealizedPnl) === 'bull'
                                ? 'text-bull'
                                : pnlTone(trade.unrealizedPnl) === 'bear'
                                  ? 'text-bear'
                                  : 'text-slate-200',
                            )}
                          >
                            {fmtSigned(trade.unrealizedPnl)}
                          </div>
                        </div>
                        <div className="text-right font-mono text-sm text-slate-400">{fmtPct(trade.pnlPct)}</div>
                      </div>
                      <div className="space-y-1.5">
                        <Row label="Entry" value={fmtPrice(trade.entryPrice)} />
                        <Row label="Entry time" value={fmtDateTime(trade.entryTime)} />
                        <Row label="Quantity" value={fmtNumber(trade.quantity, 6)} />
                        <Row label="Margin" value={fmtNumber(trade.margin, 2)} />
                        <Row label="Leverage" value={`${fmtNumber(trade.leverage, 1)}×`} />
                        <Row label="Entry fee" value={fmtNumber(trade.fees, 2)} />
                        <Row label="Last price" value={fmtPrice(trade.lastPrice ?? snapshot.price)} />
                        {trade.exitExtremeTime && <Row label="Exit extreme" value={fmtDateTime(trade.exitExtremeTime)} />}
                      </div>
                      {snapshot.exitPending ? (
                        <div className="rounded-xl border border-warn/30 bg-warn/[0.08] p-3">
                          <div className="flex items-center gap-2 text-xs font-semibold text-warn">
                            <AlertTriangle className="h-3.5 w-3.5" /> Potential exit confirmation
                          </div>
                          <p className="mt-1 text-[11px] leading-relaxed text-warn/80">{snapshot.exitPending.message}</p>
                          <div className="mt-2 flex justify-between font-mono text-[10px] text-warn/70">
                            <span>{snapshot.exitPending.candleColor} candle</span>
                            <span>expected {snapshot.exitPending.expectedColor}</span>
                          </div>
                        </div>
                      ) : (
                        <p className="rounded-xl border border-white/[0.06] bg-white/[0.02] p-3 text-[11px] leading-relaxed text-slate-500">
                          {trade.exitSensitivity === 'extreme'
                            ? 'Extreme exit sensitivity: the trade closes immediately on the first confirmed opposite-extreme touch (live price is also checked intrabar).'
                            : 'Regular exit sensitivity: waits for the opposite extreme followed by a reverted-colour closed candle.'}
                        </p>
                      )}
                    </>
                  ) : snapshot.current ? (
                    <>
                      <div className="flex items-center justify-between">
                        <Badge tone={directionTone(snapshot.current.direction)}>{snapshot.current.direction}</Badge>
                        <span className="text-xs text-slate-500">{titleCase(snapshot.current.status)}</span>
                      </div>
                      <div className="space-y-1.5">
                        <Row label="Extreme zone" value={snapshot.current.extremeZone} />
                        <Row label="Extreme value" value={fmtSigned(snapshot.current.extremeValue)} />
                        <Row label="Extreme time" value={fmtDateTime(snapshot.current.extremeTime)} />
                        <Row label="Reversal" value={snapshot.current.reversalTime ? fmtDateTime(snapshot.current.reversalTime) : 'pending'} />
                        <Row label="Entry sensitivity" value={snapshot.current.entrySensitivity} />
                        <Row label="Exit sensitivity" value={snapshot.current.exitSensitivity} />
                        <Row label="Config hash" value={snapshot.current.configHash || '—'} />
                      </div>
                      <p className="rounded-xl border border-white/[0.06] bg-white/[0.02] p-3 text-[11px] leading-relaxed text-slate-500">
                        Waiting for CT Volume colour alignment and price beyond the EMA before entry can be confirmed.
                        The engine never front-runs the confirmation candle.
                      </p>
                    </>
                  ) : (
                    <div className="py-6 text-center">
                      <ShieldCheck className="mx-auto h-8 w-8 text-slate-600" />
                      <p className="mt-2 text-sm font-medium text-slate-300">No open position</p>
                      <p className="mt-1 text-xs text-slate-500">
                        The engine is flat and scanning for a new extreme.
                      </p>
                    </div>
                  )}
                </CardBody>
              </Card>

              <IndicatorPanel
                indicators={indicators}
                config={config ?? undefined}
                comparison={snapshot?.comparison}
                calculationMode={snapshot?.calculationMode}
                provisional={snapshot?.provisional}
                calculatedAt={snapshot?.calculatedAt}
              />

              <Card>
                <CardHeader
                  title="Live event feed"
                  subtitle="WebSocket transitions"
                  action={<Badge tone="accent" dot>{feed.length}</Badge>}
                />
                <div className="panel-divide">
                  {feed.length === 0 ? (
                    <div className="px-5 py-6 text-center text-xs text-slate-500">
                      Signal and provisional-exit events arrive here in real time.
                    </div>
                  ) : (
                    feed.slice(0, 8).map((item) => (
                      <button
                        key={item.id}
                        onClick={() => item.signal && handleSelectSignal(item.signal)}
                        className="flex w-full items-start gap-3 px-5 py-3 text-left transition hover:bg-white/[0.03]"
                      >
                        <span
                          className={cn(
                            'mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full',
                            item.type === 'error' ? 'bg-bear' : item.type === 'exit_pending' ? 'bg-warn' : 'bg-accent-400',
                          )}
                        />
                        <div className="min-w-0 flex-1">
                          <div className="flex items-center justify-between gap-2">
                            <span className="truncate text-xs font-semibold text-slate-200">{item.label}</span>
                            <span className="shrink-0 text-[10px] text-slate-600">{timeAgo(item.time)}</span>
                          </div>
                          <div className="mt-0.5 truncate text-[10px] uppercase tracking-wide text-slate-500">
                            {item.exchange} · {item.symbol} · {item.timeframe}
                          </div>
                          {item.detail && <div className="mt-1 line-clamp-2 text-[11px] text-slate-500">{item.detail}</div>}
                        </div>
                      </button>
                    ))
                  )}
                </div>
              </Card>
            </div>
          </div>

          <Card>
            <CardHeader
              title="Actionable signals"
              subtitle="Open setups across every exchange, pair and timeframe"
              action={
                <span className="flex items-center gap-1.5 text-[11px] text-slate-500">
                  <Zap className="h-3.5 w-3.5 text-accent-400" /> {openSignals.length} open
                </span>
              }
            />
            {openSignals.length === 0 ? (
              <EmptyState title="No open setups" description="All streams are currently flat." icon={<Gauge className="h-8 w-8" />} />
            ) : (
              <div className="grid gap-3 p-4 sm:grid-cols-2 xl:grid-cols-3">
                {openSignals.slice(0, 9).map((signal) => (
                  <button
                    key={signal.id}
                    onClick={() => {
                      selectStream(signal)
                      if (signal.id && signal.id !== NIL_UUID) {
                        navigate(`/signals/${signal.id}`)
                      }
                    }}
                    className={cn(
                      'rounded-xl border p-3 text-left transition hover:bg-white/[0.03]',
                      signal.direction === 'LONG' ? 'border-bull/20' : 'border-bear/20',
                    )}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex items-center gap-2">
                        <Badge tone={directionTone(signal.direction)}>{signal.direction}</Badge>
                        <span className="text-xs font-semibold text-slate-200">
                          {signal.symbol} <span className="text-slate-500">· {signal.timeframe}</span>
                        </span>
                      </div>
                      <span className="text-[10px] uppercase tracking-wide text-slate-600">{signal.exchange}</span>
                    </div>
                    <div className="mt-2 flex items-center justify-between text-[11px] text-slate-500">
                      <span>{titleCase(signal.status)}</span>
                      <span className="font-mono text-slate-400">{fmtSigned(signal.extremeValue)}</span>
                    </div>
                    <div className="mt-1 text-[10px] text-slate-600">{timeAgo(signal.updatedAt)}</div>
                  </button>
                ))}
              </div>
            )}
          </Card>
        </>
      )}
    </>
  )
}

function Metric({ label, value }: { label: string; value: string }) {
  return (
    <div>
      <div className="text-[10px] font-semibold uppercase tracking-[0.09em] text-slate-600">{label}</div>
      <div className="mt-0.5 font-mono text-sm tabular-nums text-slate-200">{value}</div>
    </div>
  )
}

function MiniInfo({ label, value, tone = 'neutral' }: { label: string; value: string; tone?: 'neutral' | 'bull' | 'bear' }) {
  return (
    <div className="rounded-xl border border-white/[0.06] bg-white/[0.02] p-3">
      <div className="text-[10px] font-semibold uppercase tracking-[0.09em] text-slate-600">{label}</div>
      <div
        className={cn(
          'mt-1 font-mono text-sm tabular-nums',
          tone === 'bull' ? 'text-bull' : tone === 'bear' ? 'text-bear' : 'text-slate-200',
        )}
      >
        {value}
      </div>
    </div>
  )
}

function Row({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex items-center justify-between gap-3 text-xs">
      <span className="text-slate-500">{label}</span>
      <span className="font-mono tabular-nums text-slate-200">{value}</span>
    </div>
  )
}
