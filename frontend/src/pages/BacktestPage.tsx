import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react'
import {
  ArrowDownRight,
  ArrowUpRight,
  FlaskConical,
  Percent,
  Play,
  RefreshCw,
  Save,
  Target,
  Trash2,
  Wallet,
} from 'lucide-react'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import {
  browserTimezone,
  directionTone,
  fmtDateTime,
  fmtNumber,
  fmtPct,
  fmtPrice,
  fmtSigned,
  pnlTone,
  toDateTimeInput,
  titleCase,
} from '@/lib/format'
import type { Backtest, BacktestConfig, BacktestTrade, Timeframe } from '@/lib/types'
import { EquityChart } from '@/components/EquityChart'
import {
  Badge,
  Button,
  Card,
  CardBody,
  CardHeader,
  EmptyState,
  Field,
  Input,
  Progress,
  SectionTitle,
  Select,
  Spinner,
} from '@/components/ui'

const TIMEFRAMES: Timeframe[] = ['1m', '5m', '15m']
const EXCHANGES = ['binance', 'bybit', 'okx']

interface FormState {
  initialCapital: string
  symbol: string
  exchange: string
  entrySensitivity: 'regular' | 'high'
  exitSensitivity: 'regular' | 'extreme'
  capitalMode: 'compound' | 'independent'
  timeframe: Timeframe
  startTime: string
  endTime: string
  timezone: string
  leverage: string
  feeRate: string
  ctMaLength: string
  rsiLength: string
  openSmoothing: string
}

function dateDaysAgo(days: number): string {
  const date = new Date()
  date.setDate(date.getDate() - days)
  return toDateTimeInput(date)
}

function localInput(value?: string): string {
  if (!value) return ''
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  return toDateTimeInput(date)
}

function defaultForm(): FormState {
  return {
    initialCapital: '10000',
    symbol: 'BTCUSDT',
    exchange: 'binance',
    entrySensitivity: 'regular',
    exitSensitivity: 'regular',
    capitalMode: 'compound',
    timeframe: '1m',
    startTime: dateDaysAgo(30),
    endTime: toDateTimeInput(new Date()),
    timezone: browserTimezone(),
    leverage: '1',
    feeRate: '0.001',
    ctMaLength: '30',
    rsiLength: '10',
    openSmoothing: '5',
  }
}

function formFromConfig(config: BacktestConfig): FormState {
  const fallback = defaultForm()
  return {
    initialCapital: String(config.initialCapital ?? 10000),
    symbol: config.symbol || fallback.symbol,
    exchange: config.exchange || fallback.exchange,
    entrySensitivity: config.entrySensitivity === 'high' ? 'high' : 'regular',
    exitSensitivity: config.exitSensitivity === 'extreme' ? 'extreme' : 'regular',
    capitalMode: config.capitalMode === 'independent' ? 'independent' : 'compound',
    timeframe: (config.timeframe as Timeframe) || fallback.timeframe,
    startTime: localInput(config.startTime) || fallback.startTime,
    endTime: localInput(config.endTime) || fallback.endTime,
    timezone: config.timezone || fallback.timezone,
    leverage: String(config.leverage ?? 1),
    feeRate: String(config.feeRate ?? 0.001),
    ctMaLength: String(config.ctMaLength ?? 30),
    rsiLength: String(config.rsiLength ?? 10),
    openSmoothing: String(config.openSmoothing ?? 5),
  }
}

function configFromForm(form: FormState): BacktestConfig {
  return {
    initialCapital: Number(form.initialCapital),
    symbol: form.symbol.trim().toUpperCase(),
    exchange: form.exchange,
    entrySensitivity: form.entrySensitivity,
    exitSensitivity: form.exitSensitivity,
    capitalMode: form.capitalMode,
    timeframe: form.timeframe,
    startTime: form.startTime,
    endTime: form.endTime,
    timezone: form.timezone || 'UTC',
    leverage: Number(form.leverage),
    feeRate: Number(form.feeRate),
    ctMaLength: Number(form.ctMaLength),
    rsiLength: Number(form.rsiLength),
    openSmoothing: Number(form.openSmoothing),
  }
}

function validate(config: BacktestConfig): string | null {
  const numbers: Array<[string, number]> = [
    ['initial capital', config.initialCapital],
    ['leverage', config.leverage],
    ['CT MA length', config.ctMaLength],
    ['RSI length', config.rsiLength],
    ['open smoothing', config.openSmoothing],
  ]
  for (const [name, value] of numbers) {
    if (!Number.isFinite(value) || value <= 0) return `${name} must be greater than zero`
  }
  if (!Number.isFinite(config.feeRate) || config.feeRate < 0 || config.feeRate > 0.1) {
    return 'fee rate must be between 0 and 0.1 (0.001 = 0.1%)'
  }
  if (!config.startTime || !config.endTime) return 'start and end times are required'
  if (new Date(config.endTime).getTime() <= new Date(config.startTime).getTime()) {
    return 'end time must be after the start time'
  }
  return null
}

const statusTone = (status: Backtest['status']) => {
  switch (status) {
    case 'completed':
      return 'accent' as const
    case 'running':
      return 'info' as const
    case 'pending':
      return 'warn' as const
    default:
      return 'bear' as const
  }
}

export function BacktestPage() {
  const [form, setForm] = useState<FormState>(defaultForm)
  const [backtests, setBacktests] = useState<Backtest[]>([])
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [selected, setSelected] = useState<Backtest | null>(null)
  const [trades, setTrades] = useState<BacktestTrade[]>([])
  const [tradesTotal, setTradesTotal] = useState(0)
  const [loadingList, setLoadingList] = useState(true)
  const [loadingDetail, setLoadingDetail] = useState(false)
  const [running, setRunning] = useState(false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [reference, setReference] = useState(0)
  const [symbols, setSymbols] = useState<string[]>(['BTCUSDT', 'SOLUSDT'])

  const loadList = useCallback(async () => {
    try {
      const response = await api.backtests({ limit: 50 })
      setBacktests(response.data ?? [])
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load backtests')
    } finally {
      setLoadingList(false)
    }
  }, [])

  useEffect(() => {
    let active = true
    Promise.all([api.getBacktestPreset(), api.backtests({ limit: 50 }), api.markets()])
      .then(([preset, list, marketResponse]) => {
        if (!active) return
        setForm(formFromConfig(preset.data))
        setBacktests(list.data ?? [])
        setSymbols((previous) =>
          Array.from(new Set([...previous, ...marketResponse.data.map((market) => market.symbol)])).sort(),
        )
      })
      .catch((err: unknown) => {
        if (active) setError(err instanceof Error ? err.message : 'Failed to load backtest workspace')
      })
      .finally(() => {
        if (active) setLoadingList(false)
      })
    return () => {
      active = false
    }
  }, [])

  const hasActive = useMemo(
    () => backtests.some((item) => item.status === 'pending' || item.status === 'running'),
    [backtests],
  )

  useEffect(() => {
    if (!hasActive) return
    const id = window.setInterval(() => {
      void loadList()
      setReference((value) => value + 1)
    }, 2500)
    return () => window.clearInterval(id)
  }, [hasActive, loadList])

  useEffect(() => {
    if (!selectedId) {
      setSelected(null)
      setTrades([])
      setTradesTotal(0)
      return
    }
    let active = true
    setLoadingDetail(true)
    api
      .backtest(selectedId)
      .then((response) => {
        if (!active) return
        setSelected(response.data)
        if (response.data.status === 'completed') {
          return api.backtestTrades(selectedId, { limit: 500 }).then((tradeResponse) => {
            if (!active) return
            setTrades(tradeResponse.data ?? [])
            setTradesTotal(tradeResponse.total)
          })
        }
        setTrades([])
        setTradesTotal(0)
      })
      .catch((err: unknown) => {
        if (active) setError(err instanceof Error ? err.message : 'Failed to load backtest')
      })
      .finally(() => {
        if (active) setLoadingDetail(false)
      })
    return () => {
      active = false
    }
  }, [selectedId, reference])

  const update = <K extends keyof FormState>(key: K, value: FormState[K]) =>
    setForm((previous) => ({ ...previous, [key]: value }))

  const savePreset = async () => {
    const config = configFromForm(form)
    const problem = validate(config)
    if (problem) {
      setError(problem)
      return
    }
    setSaving(true)
    setError('')
    setNotice('')
    try {
      await api.saveBacktestPreset(config)
      setNotice('Preset saved. New runs will use these defaults.')
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save preset')
    } finally {
      setSaving(false)
    }
  }

  const runBacktest = async () => {
    const config = configFromForm(form)
    const problem = validate(config)
    if (problem) {
      setError(problem)
      return
    }
    setRunning(true)
    setError('')
    setNotice('')
    try {
      const response = await api.createBacktest(config)
      const created = response.data
      setBacktests((previous) => [created, ...previous])
      setSelectedId(created.id)
      setNotice('Backtest queued. Candles are replayed one at a time — no lookahead.')
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to start backtest')
    } finally {
      setRunning(false)
    }
  }

  const remove = async (id: string) => {
    if (!window.confirm('Delete this backtest and all of its persisted trades?')) return
    try {
      await api.deleteBacktest(id)
      setBacktests((previous) => previous.filter((item) => item.id !== id))
      if (selectedId === id) {
        setSelectedId(null)
        setSelected(null)
        setTrades([])
        setTradesTotal(0)
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to delete backtest')
    }
  }

  const summary = selected?.summary
  const returnPct = summary?.totalReturnPct ?? 0
  const completed = backtests.filter((item) => item.status === 'completed')
  const bestRun = completed.reduce<Backtest | null>((best, item) => {
    if (!item.summary) return best
    if (!best?.summary) return item
    return item.summary.totalReturnPct > best.summary.totalReturnPct ? item : best
  }, null)

  return (
    <>
      <SectionTitle
        title="Backtests"
        subtitle="Deterministic candle-by-candle replay with warm-up, fees, leverage and an equity curve."
        action={
          <div className="flex items-center gap-2">
            <Badge tone="neutral">{backtests.length} runs</Badge>
            <Button variant="secondary" size="sm" onClick={() => void loadList()} loading={loadingList}>
              <RefreshCw className="h-3.5 w-3.5" /> Refresh
            </Button>
          </div>
        }
      />

      {error && (
        <div className="rounded-xl border border-bear/25 bg-bear/[0.07] px-4 py-3 text-sm text-bear">{error}</div>
      )}
      {notice && (
        <div className="rounded-xl border border-accent-500/25 bg-accent-500/[0.07] px-4 py-3 text-sm text-accent-400">
          {notice}
        </div>
      )}

      <div className="grid gap-4 xl:grid-cols-3">
        <Card className="xl:col-span-1">
          <CardHeader
            title="Configuration"
            subtitle="Saved as the default preset for future runs"
            action={<Badge tone="accent">{form.timeframe}</Badge>}
          />
          <CardBody>
            <form
              className="space-y-3"
              onSubmit={(event) => {
                event.preventDefault()
                void runBacktest()
              }}
            >
              <div className="grid grid-cols-2 gap-3">
                <Field label="Exchange">
                  <Select value={form.exchange} onChange={(event) => update('exchange', event.target.value)}>
                    {EXCHANGES.map((exchange) => (
                      <option key={exchange} value={exchange}>
                        {exchange}
                      </option>
                    ))}
                  </Select>
                </Field>
                <Field label="Symbol">
                  <Select value={form.symbol} onChange={(event) => update('symbol', event.target.value)}>
                    {[...new Set([...symbols, form.symbol])].sort().map((symbol) => (
                      <option key={symbol} value={symbol}>
                        {symbol}
                      </option>
                    ))}
                  </Select>
                </Field>
                <Field label="Timeframe">
                  <Select
                    value={form.timeframe}
                    onChange={(event) => update('timeframe', event.target.value as Timeframe)}
                  >
                    {TIMEFRAMES.map((tf) => (
                      <option key={tf} value={tf}>
                        {tf}
                      </option>
                    ))}
                  </Select>
                </Field>
                <Field label="Entry sensitivity">
                  <Select
                    value={form.entrySensitivity}
                    onChange={(event) => update('entrySensitivity', event.target.value as 'regular' | 'high')}
                  >
                    <option value="regular">Regular (band entry)</option>
                    <option value="high">High (cross beyond)</option>
                  </Select>
                </Field>
                <Field label="Exit sensitivity">
                  <Select
                    value={form.exitSensitivity}
                    onChange={(event) => update('exitSensitivity', event.target.value as 'regular' | 'extreme')}
                  >
                    <option value="regular">Regular (reverted candle)</option>
                    <option value="extreme">Extreme (first touch)</option>
                  </Select>
                </Field>
                <Field label="Capital mode">
                  <Select
                    value={form.capitalMode}
                    onChange={(event) => update('capitalMode', event.target.value as 'compound' | 'independent')}
                  >
                    <option value="compound">Shared / compounding</option>
                    <option value="independent">Independent per trade</option>
                  </Select>
                </Field>
                <Field label="Start" hint="local">
                  <Input
                    type="datetime-local"
                    value={form.startTime}
                    onChange={(event) => update('startTime', event.target.value)}
                  />
                </Field>
                <Field label="End" hint="local">
                  <Input
                    type="datetime-local"
                    value={form.endTime}
                    onChange={(event) => update('endTime', event.target.value)}
                  />
                </Field>
              </div>

              <p className="rounded-xl border border-white/[0.06] bg-white/[0.02] p-3 text-[11px] leading-relaxed text-slate-500">
                {form.capitalMode === 'independent'
                  ? 'Independent: every trade receives the full initial capital. Losses and liquidations do not stop the run; the summary aggregates all trades.'
                  : 'Shared / compounding: one capital pool is carried trade to trade. The run stops and is marked terminated if the account is liquidated or capital is exhausted.'}
              </p>

              <Field label="Timezone" hint="IANA name">
                <Input value={form.timezone} onChange={(event) => update('timezone', event.target.value)} />
              </Field>

              <div className="grid grid-cols-2 gap-3">
                <Field label="Initial capital">
                  <Input
                    type="number"
                    min={1}
                    step="any"
                    value={form.initialCapital}
                    onChange={(event) => update('initialCapital', event.target.value)}
                  />
                </Field>
                <Field label="Leverage" hint="×">
                  <Input
                    type="number"
                    min={1}
                    max={125}
                    step="any"
                    value={form.leverage}
                    onChange={(event) => update('leverage', event.target.value)}
                  />
                </Field>
                <Field label="Fee rate" hint="per side">
                  <Input
                    type="number"
                    min={0}
                    max={0.1}
                    step="0.0001"
                    value={form.feeRate}
                    onChange={(event) => update('feeRate', event.target.value)}
                  />
                </Field>
                <Field label="RSI length">
                  <Input
                    type="number"
                    min={2}
                    max={200}
                    value={form.rsiLength}
                    onChange={(event) => update('rsiLength', event.target.value)}
                  />
                </Field>
                <Field label="Open smoothing">
                  <Input
                    type="number"
                    min={1}
                    max={100}
                    value={form.openSmoothing}
                    onChange={(event) => update('openSmoothing', event.target.value)}
                  />
                </Field>
                <Field label="CT MA length">
                  <Input
                    type="number"
                    min={2}
                    max={500}
                    value={form.ctMaLength}
                    onChange={(event) => update('ctMaLength', event.target.value)}
                  />
                </Field>
              </div>

              <div className="flex items-center gap-2 pt-1">
                <Button type="submit" loading={running} className="flex-1">
                  <Play className="h-4 w-4" /> Run backtest
                </Button>
                <Button type="button" variant="secondary" onClick={() => void savePreset()} loading={saving}>
                  <Save className="h-4 w-4" /> Save
                </Button>
              </div>
              <p className="text-[11px] leading-relaxed text-slate-500">
                Warm-up candles are fetched before the range so every indicator is fully seeded. Entries only use the
                close of the confirmation candle; open trades are closed at the last candle.
              </p>
            </form>
          </CardBody>
        </Card>

        <Card className="xl:col-span-2">
          <CardHeader
            title="Runs"
            subtitle={bestRun?.summary ? `Best run ${fmtPct(bestRun.summary.totalReturnPct)} on ${bestRun.symbol}` : 'Select a run to inspect its equity curve'}
            action={hasActive ? <Badge tone="info" dot>processing</Badge> : undefined}
          />
          {loadingList ? (
            <div className="flex items-center justify-center gap-2 py-16 text-sm text-slate-500">
              <Spinner /> Loading runs…
            </div>
          ) : backtests.length === 0 ? (
            <EmptyState
              title="No backtests yet"
              description="Configure a range and run your first replay. Results, trades and the equity curve are persisted."
              icon={<FlaskConical className="h-8 w-8" />}
            />
          ) : (
            <div className="panel-divide max-h-[560px] overflow-y-auto">
              {backtests.map((item) => {
                const isSelected = item.id === selectedId
                const result = item.summary?.totalReturnPct
                return (
                  <button
                    key={item.id}
                    onClick={() => setSelectedId(item.id)}
                    className={cn(
                      'flex w-full flex-col gap-2 px-5 py-3 text-left transition hover:bg-white/[0.03]',
                      isSelected && 'bg-accent-500/[0.06]',
                    )}
                  >
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <div className="flex items-center gap-2">
                        <Badge tone={statusTone(item.status)} dot={item.status === 'running'}>
                          {item.status}
                        </Badge>
                        <span className="text-xs font-semibold text-slate-200">
                          {item.symbol} <span className="text-slate-500">· {item.timeframe}</span>
                        </span>
                        <span className="text-[10px] uppercase tracking-wide text-slate-600">{item.exchange}</span>
                      </div>
                      {result !== undefined ? (
                        <span
                          className={cn(
                            'flex items-center gap-1 font-mono text-xs font-semibold tabular-nums',
                            result >= 0 ? 'text-bull' : 'text-bear',
                          )}
                        >
                          {result >= 0 ? <ArrowUpRight className="h-3 w-3" /> : <ArrowDownRight className="h-3 w-3" />}
                          {fmtPct(result)}
                        </span>
                      ) : (
                        <span className="font-mono text-[11px] text-slate-500">
                          {item.status === 'failed' ? 'failed' : `${item.progress}%`}
                        </span>
                      )}
                    </div>
                    <div className="text-[10px] text-slate-500">
                      {fmtDateTime(item.startTime)} → {fmtDateTime(item.endTime)} · {item.timezone}
                    </div>
                    {item.status === 'running' || item.status === 'pending' ? (
                      <Progress value={item.progress} tone={item.status === 'pending' ? 'warn' : 'accent'} />
                    ) : item.status === 'failed' ? (
                      <div className="text-[10px] text-bear">{item.error || 'Run failed'}</div>
                    ) : (
                      item.summary && (
                        <div className="flex flex-wrap gap-x-4 gap-y-1 font-mono text-[10px] text-slate-500">
                          <span>{item.summary.totalTrades} trades</span>
                          <span>{fmtNumber(item.summary.winRate, 1)}% win</span>
                          <span>fees {fmtNumber(item.summary.totalFees, 2)}</span>
                          <span>max DD {fmtNumber(item.summary.maxDrawdownPct, 1)}%</span>
                        </div>
                      )
                    )}
                  </button>
                )
              })}
            </div>
          )}
        </Card>
      </div>

      {selected && (
        <>
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div>
              <h2 className="text-lg font-semibold tracking-tight text-white">
                {selected.symbol} · {selected.timeframe} · {selected.entrySensitivity}/{selected.exitSensitivity} ·{' '}
                {selected.capitalMode}
              </h2>
              <p className="text-xs text-slate-500">
                {selected.exchange} · {fmtDateTime(selected.startTime)} → {fmtDateTime(selected.endTime)} ·{' '}
                {selected.candlesProcessed.toLocaleString()} candles processed
              </p>
            </div>
            <div className="flex items-center gap-2">
              <Button variant="ghost" size="sm" onClick={() => setReference((value) => value + 1)} loading={loadingDetail}>
                <RefreshCw className="h-3.5 w-3.5" /> Refresh
              </Button>
              <Button variant="danger" size="sm" onClick={() => void remove(selected.id)}>
                <Trash2 className="h-3.5 w-3.5" /> Delete
              </Button>
            </div>
          </div>

          {selected.status === 'failed' && (
            <div className="rounded-xl border border-bear/25 bg-bear/[0.07] px-4 py-3 text-sm text-bear">
              {selected.error || 'The backtest failed.'}
            </div>
          )}

          {selected.status === 'pending' || selected.status === 'running' ? (
            <Card>
              <CardBody className="space-y-3">
                <div className="flex items-center justify-between text-sm">
                  <span className="flex items-center gap-2 text-slate-300">
                    <Spinner /> Replaying candles and evaluating the state machine…
                  </span>
                  <span className="font-mono text-xs text-slate-400">{selected.progress}%</span>
                </div>
                <Progress value={selected.progress} />
                <p className="text-[11px] text-slate-500">
                  {selected.candlesProcessed.toLocaleString()} candles processed. The worker updates progress as it pages
                  through history.
                </p>
              </CardBody>
            </Card>
          ) : (
            summary && (
              <>
                <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
                  <SummaryStat
                    label="Final capital"
                    value={fmtNumber(summary.finalCapital, 2)}
                    hint={`from ${fmtNumber(summary.initialCapital, 2)}`}
                    tone={summary.totalPnl >= 0 ? 'bull' : 'bear'}
                    icon={<Wallet className="h-4 w-4" />}
                  />
                  <SummaryStat
                    label="Net return"
                    value={fmtPct(summary.totalReturnPct)}
                    hint={`${fmtSigned(summary.totalPnl, 2)} PnL`}
                    tone={summary.totalReturnPct >= 0 ? 'bull' : 'bear'}
                    icon={<Percent className="h-4 w-4" />}
                  />
                  <SummaryStat
                    label="Trades"
                    value={`${summary.totalTrades}`}
                    hint={`${summary.wins}W / ${summary.losses}L / ${summary.breakeven}BE`}
                    tone="neutral"
                    icon={<Target className="h-4 w-4" />}
                  />
                  <SummaryStat
                    label="Win rate"
                    value={`${fmtNumber(summary.winRate, 1)}%`}
                    hint={`max drawdown ${fmtNumber(summary.maxDrawdownPct, 1)}%`}
                    tone={summary.winRate >= 50 ? 'accent' : 'warn'}
                    icon={<FlaskConical className="h-4 w-4" />}
                  />
                </div>

                <div className="grid gap-4 xl:grid-cols-3">
                  <div className="xl:col-span-2">
                    <EquityChart trades={trades} initialCapital={summary.initialCapital} />
                  </div>
                  <Card>
                    <CardHeader title="Result breakdown" subtitle="After fees and leverage" />
                    <CardBody className="space-y-1">
                      <Row label="Gross profit" value={fmtNumber(summary.grossProfit, 2)} tone="bull" />
                      <Row label="Gross loss" value={fmtNumber(summary.grossLoss, 2)} tone="bear" />
                      <Row label="Total fees" value={fmtNumber(summary.totalFees, 2)} tone="warn" />
                      <Row label="Net PnL" value={fmtSigned(summary.totalPnl, 2)} tone={summary.totalPnl >= 0 ? 'bull' : 'bear'} />
                      <Row label="Return" value={fmtPct(summary.totalReturnPct)} tone={returnPct >= 0 ? 'bull' : 'bear'} />
                      <Row label="Max drawdown" value={`${fmtNumber(summary.maxDrawdownPct, 1)}%`} tone="bear" />
                      <Row label="Leverage" value={`${fmtNumber(selected.leverage, 1)}×`} />
                      <Row label="Fee rate" value={`${(selected.feeRate * 100).toFixed(3)}%`} />
                      <Row label="Capital mode" value={titleCase(selected.capitalMode)} />
                      <Row label="Entry / exit" value={`${selected.entrySensitivity} / ${selected.exitSensitivity}`} />
                      <Row label="Avg PnL" value={fmtSigned(summary.averagePnl ?? 0, 2)} />
                      <Row label="Avg win / loss" value={`${fmtSigned(summary.averageWin ?? 0, 2)} / ${fmtSigned(summary.averageLoss ?? 0, 2)}`} />
                      <Row label="Liquidated" value={`${summary.liquidatedTrades ?? 0}`} tone={(summary.liquidatedTrades ?? 0) > 0 ? 'bear' : 'neutral'} />
                      {summary.terminatedEarly && <Row label="Terminated" value="capital exhausted" tone="warn" />}
                      {summary.fidelity === 'approximate' && (
                        <p className="pt-2 text-xs text-warn/90">
                          {summary.fidelityNote ||
                            'Approximate: this mode needs intrabar data that is not available for historical periods.'}
                        </p>
                      )}
                      <Row label="Indicators" value={`RSI ${selected.rsiLength} · smooth ${selected.openSmoothing} · CT ${selected.ctMaLength}`} />
                      <Row
                        label="Calculation mode"
                        value={summary.calculationMode === 'realtime' ? 'Real-time' : 'Candle close'}
                        tone={summary.fidelity === 'approximate' ? 'warn' : 'neutral'}
                      />
                      <Row label="Completed" value={fmtDateTime(selected.completedAt)} />
                    </CardBody>
                  </Card>
                </div>

                <Card>
                  <CardHeader
                    title="Trades"
                    subtitle={`${tradesTotal} closed trade${tradesTotal === 1 ? '' : 's'} persisted · showing ${trades.length}`}
                    action={<Badge tone={summary.totalPnl >= 0 ? 'bull' : 'bear'}>{fmtPct(summary.totalReturnPct)}</Badge>}
                  />
                  {trades.length === 0 ? (
                    <EmptyState title="No trades in this range" description="The state machine did not complete any setups over the selected candles." />
                  ) : (
                    <div className="overflow-x-auto">
                      <table className="w-full min-w-[1120px] border-collapse text-sm">
                        <thead>
                          <tr className="border-b border-white/[0.06] text-left text-[10px] uppercase tracking-[0.1em] text-slate-500">
                            <th className="px-4 py-2.5 font-semibold">#</th>
                            <th className="px-4 py-2.5 font-semibold">Side</th>
                            <th className="px-4 py-2.5 font-semibold">Entry</th>
                            <th className="px-4 py-2.5 font-semibold">Exit</th>
                            <th className="px-4 py-2.5 text-right font-semibold">Qty</th>
                            <th className="px-4 py-2.5 text-right font-semibold">Fees</th>
                            <th className="px-4 py-2.5 text-right font-semibold">Net PnL</th>
                            <th className="px-4 py-2.5 text-right font-semibold">Return</th>
                            <th className="px-4 py-2.5 text-right font-semibold">Capital</th>
                            <th className="px-4 py-2.5 font-semibold">Exit sens.</th>
                            <th className="px-4 py-2.5 font-semibold">Exit reason</th>
                          </tr>
                        </thead>
                        <tbody>
                          {trades.map((trade) => (
                            <tr key={trade.id} className="border-b border-white/[0.04] last:border-0">
                              <td className="px-4 py-2.5 font-mono text-xs text-slate-500">{trade.seq}</td>
                              <td className="px-4 py-2.5">
                                <Badge tone={directionTone(trade.direction)}>{trade.direction}</Badge>
                              </td>
                              <td className="px-4 py-2.5">
                                <div className="font-mono text-xs tabular-nums text-slate-200">{fmtPrice(trade.entryPrice)}</div>
                                <div className="text-[10px] text-slate-600">{fmtDateTime(trade.entryTime)}</div>
                              </td>
                              <td className="px-4 py-2.5">
                                <div className="font-mono text-xs tabular-nums text-slate-200">{fmtPrice(trade.exitPrice)}</div>
                                <div className="text-[10px] text-slate-600">{fmtDateTime(trade.exitTime)}</div>
                              </td>
                              <td className="px-4 py-2.5 text-right font-mono text-xs tabular-nums text-slate-300">
                                {fmtNumber(trade.quantity, 6)}
                              </td>
                              <td className="px-4 py-2.5 text-right font-mono text-xs tabular-nums text-slate-400">
                                {fmtNumber(trade.fees, 4)}
                              </td>
                              <td
                                className={cn(
                                  'px-4 py-2.5 text-right font-mono text-xs font-semibold tabular-nums',
                                  pnlTone(trade.netPnl) === 'bull' ? 'text-bull' : pnlTone(trade.netPnl) === 'bear' ? 'text-bear' : 'text-slate-300',
                                )}
                              >
                                {fmtSigned(trade.netPnl, 2)}
                              </td>
                              <td
                                className={cn(
                                  'px-4 py-2.5 text-right font-mono text-xs tabular-nums',
                                  trade.pnlPct >= 0 ? 'text-bull' : 'text-bear',
                                )}
                              >
                                {fmtPct(trade.pnlPct)}
                              </td>
                              <td className="px-4 py-2.5 text-right font-mono text-xs tabular-nums text-slate-300">
                                {fmtNumber(trade.finalCapital, 2)}
                              </td>
                              <td className="px-4 py-2.5">
                                <Badge tone={trade.exitSensitivity === 'extreme' ? 'warn' : 'neutral'}>
                                  {trade.exitSensitivity ?? '—'}
                                </Badge>
                              </td>
                              <td className="px-4 py-2.5 text-[11px] text-slate-500">
                                <div>{titleCase(trade.exitReason)}</div>
                                {trade.liquidated && <div className="text-[10px] font-semibold uppercase text-bear">liquidated</div>}
                              </td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  )}
                </Card>
              </>
            )
          )}
        </>
      )}
    </>
  )
}

function SummaryStat({
  label,
  value,
  hint,
  tone,
  icon,
}: {
  label: string
  value: string
  hint: string
  tone: 'bull' | 'bear' | 'accent' | 'warn' | 'neutral'
  icon: ReactNode
}) {
  const toneClass =
    tone === 'bull'
      ? 'text-bull'
      : tone === 'bear'
        ? 'text-bear'
        : tone === 'accent'
          ? 'text-accent-400'
          : tone === 'warn'
            ? 'text-warn'
            : 'text-slate-100'
  return (
    <Card className="p-4">
      <div className="flex items-start justify-between gap-3">
        <span className="text-[11px] font-semibold uppercase tracking-[0.09em] text-slate-500">{label}</span>
        <span className="text-slate-600">{icon}</span>
      </div>
      <div className={cn('mt-2 font-mono text-xl font-semibold tabular-nums', toneClass)}>{value}</div>
      <div className="mt-1 text-xs text-slate-500">{hint}</div>
    </Card>
  )
}

function Row({ label, value, tone = 'neutral' }: { label: string; value: string; tone?: 'bull' | 'bear' | 'warn' | 'neutral' }) {
  const toneClass =
    tone === 'bull' ? 'text-bull' : tone === 'bear' ? 'text-bear' : tone === 'warn' ? 'text-warn' : 'text-slate-200'
  return (
    <div className="flex items-center justify-between gap-3 py-1 text-xs">
      <span className="text-slate-500">{label}</span>
      <span className={cn('font-mono tabular-nums', toneClass)}>{value}</span>
    </div>
  )
}
