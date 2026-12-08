import { useEffect, useMemo, useState } from 'react'
import {
  AlertTriangle,
  Check,
  Database,
  ExternalLink,
  Radio,
  RadioTower,
  RotateCcw,
  Save,
  Settings2,
  ShieldCheck,
} from 'lucide-react'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import { fmtDateTime, fmtNumber, titleCase } from '@/lib/format'
import type { CalculationMode, EngineSession, Exchange, LiveConfig, LiveStatus, Timeframe } from '@/lib/types'
import {
  Badge,
  Button,
  Card,
  CardBody,
  CardHeader,
  Field,
  Input,
  SectionTitle,
  Select,
  Spinner,
  Toggle,
} from '@/components/ui'

const EXCHANGES = ['binance', 'bybit', 'okx']
const TIMEFRAMES: Timeframe[] = ['1m', '5m', '15m']

interface LiveForm {
  exchange: string
  symbol: string
  timeframes: Timeframe[]
  entrySensitivity: 'regular' | 'high'
  exitSensitivity: 'regular' | 'extreme'
  rsiLength: string
  openSmoothing: string
  ctMaLength: string
  ctMaType: 'SMA' | 'EMA'
  dataMode: CalculationMode
  upperBand: string
  upperExtreme: string
  lowerBand: string
  lowerExtreme: string
  capital: string
  leverage: string
  feeRate: string
}

function toForm(config: LiveConfig): LiveForm {
  return {
    exchange: config.exchange || 'binance',
    symbol: config.symbol || 'BTCUSDT',
    timeframes: (config.timeframes as Timeframe[]) ?? ['1m', '5m', '15m'],
    entrySensitivity: config.entrySensitivity === 'high' ? 'high' : 'regular',
    exitSensitivity: config.exitSensitivity === 'extreme' ? 'extreme' : 'regular',
    rsiLength: String(config.rsiLength ?? 10),
    openSmoothing: String(config.openSmoothing ?? 5),
    ctMaLength: String(config.ctMaLength ?? 30),
    ctMaType: config.ctMaType === 'EMA' ? 'EMA' : 'SMA',
    dataMode: config.dataMode === 'realtime' ? 'realtime' : 'candle_close',
    upperBand: String(config.upperBand ?? 20),
    upperExtreme: String(config.upperExtreme ?? 30),
    lowerBand: String(config.lowerBand ?? -20),
    lowerExtreme: String(config.lowerExtreme ?? -30),
    capital: String(config.capital ?? 10000),
    leverage: String(config.leverage ?? 1),
    feeRate: String(config.feeRate ?? 0.001),
  }
}

function fromForm(form: LiveForm): LiveConfig {
  return {
    exchange: form.exchange,
    symbol: form.symbol.trim().toUpperCase(),
    timeframes: form.timeframes,
    entrySensitivity: form.entrySensitivity,
    exitSensitivity: form.exitSensitivity,
    rsiLength: Number(form.rsiLength),
    openSmoothing: Number(form.openSmoothing),
    ctMaLength: Number(form.ctMaLength),
    ctMaType: form.ctMaType,
    dataMode: form.dataMode,
    upperBand: Number(form.upperBand),
    upperExtreme: Number(form.upperExtreme),
    lowerBand: Number(form.lowerBand),
    lowerExtreme: Number(form.lowerExtreme),
    capital: Number(form.capital),
    leverage: Number(form.leverage),
    feeRate: Number(form.feeRate),
  }
}

function validate(config: LiveConfig): string | null {
  if (!config.symbol) return 'symbol is required'
  if (config.timeframes.length === 0) return 'select at least one timeframe'
  const integers: Array<[string, number]> = [
    ['RSI length', config.rsiLength],
    ['open smoothing', config.openSmoothing],
    ['CT MA length', config.ctMaLength],
  ]
  for (const [name, value] of integers) {
    if (!Number.isInteger(value) || value < 1) return `${name} must be a positive integer`
  }
  if (config.upperBand <= 0 || config.upperExtreme <= 0 || config.lowerBand >= 0 || config.lowerExtreme >= 0) {
    return 'bands and extremes must straddle zero'
  }
  if (config.upperBand >= config.upperExtreme) return 'upper band must be below the upper extreme'
  if (config.lowerExtreme >= config.lowerBand) return 'lower extreme must be below the lower band'
  if (!Number.isFinite(config.capital) || config.capital <= 0) return 'capital must be greater than zero'
  if (!Number.isFinite(config.leverage) || config.leverage < 1 || config.leverage > 125) {
    return 'leverage must be between 1 and 125'
  }
  if (!Number.isFinite(config.feeRate) || config.feeRate < 0 || config.feeRate > 0.1) {
    return 'fee rate must be between 0 and 0.1'
  }
  return null
}

export function SettingsPage() {
  const [form, setForm] = useState<LiveForm | null>(null)
  const [original, setOriginal] = useState<LiveForm | null>(null)
  const [exchanges, setExchanges] = useState<Exchange[]>([])
  const [symbols, setSymbols] = useState<string[]>(['BTCUSDT', 'SOLUSDT'])
  const [status, setStatus] = useState<LiveStatus | null>(null)
  const [session, setSession] = useState<EngineSession | null>(null)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [toggling, setToggling] = useState<string | null>(null)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')

  useEffect(() => {
    let active = true
    Promise.all([api.getLiveConfig(), api.exchanges(), api.liveStatus(), api.markets(), api.liveSession()])
      .then(([configResponse, exchangeResponse, statusResponse, marketResponse, sessionResponse]) => {
        if (!active) return
        setSession(sessionResponse.data)
        const next = toForm(configResponse.data)
        setForm(next)
        setOriginal(next)
        setExchanges(exchangeResponse.data ?? [])
        setStatus(statusResponse)
        setSymbols((previous) =>
          Array.from(new Set([...previous, ...marketResponse.data.map((market) => market.symbol)])).sort(),
        )
      })
      .catch((err: unknown) => {
        if (active) setError(err instanceof Error ? err.message : 'Failed to load settings')
      })
      .finally(() => {
        if (active) setLoading(false)
      })
    return () => {
      active = false
    }
  }, [])

  const dirty = useMemo(() => {
    if (!form || !original) return false
    return JSON.stringify(form) !== JSON.stringify(original)
  }, [form, original])

  const update = <K extends keyof LiveForm>(key: K, value: LiveForm[K]) =>
    setForm((previous) => (previous ? { ...previous, [key]: value } : previous))

  const toggleTimeframe = (timeframe: Timeframe) => {
    if (!form) return
    const has = form.timeframes.includes(timeframe)
    const next = has ? form.timeframes.filter((item) => item !== timeframe) : [...form.timeframes, timeframe]
    update(
      'timeframes',
      TIMEFRAMES.filter((item) => next.includes(item)),
    )
  }

  const save = async () => {
    if (!form) return
    const config = fromForm(form)
    const problem = validate(config)
    if (problem) {
      setError(problem)
      return
    }
    setSaving(true)
    setError('')
    setNotice('')
    try {
      const response = await api.saveLiveConfig(config)
      const next = toForm(response.data)
      setForm(next)
      setOriginal(next)
      setNotice('Live configuration saved. The stream manager reloads on the next tick and rebuilds its indicators.')
      try {
        setStatus(await api.liveStatus())
        setSession((await api.liveSession()).data)
      } catch {
        // Non-fatal: the status refresh is best effort.
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save configuration')
    } finally {
      setSaving(false)
    }
  }

  const toggleExchange = async (exchange: Exchange) => {
    setToggling(exchange.code)
    setError('')
    try {
      const response = await api.patchExchange(exchange.code, !exchange.enabled)
      setExchanges((previous) =>
        previous.map((item) => (item.code === exchange.code ? { ...item, enabled: response.enabled } : item)),
      )
      setNotice(`${exchange.name} ${response.enabled ? 'enabled' : 'disabled'}.`)
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to update exchange')
    } finally {
      setToggling(null)
    }
  }

  const resetForm = () => {
    if (original) {
      setForm(original)
      setNotice('')
      setError('')
    }
  }

  if (loading || !form) {
    return (
      <div className="flex h-[40vh] items-center justify-center gap-2 text-sm text-slate-400">
        <Spinner /> Loading configuration…
      </div>
    )
  }

  const errorStreams = status?.streams.filter((stream) => stream.hasError) ?? []

  return (
    <>
      <SectionTitle
        title="Settings"
        subtitle="Live algorithm parameters, stream configuration and exchange availability."
        action={
          <div className="flex items-center gap-2">
            <Badge tone={status?.configLoaded ? 'accent' : 'warn'} dot>
              {status?.configLoaded ? 'live engine online' : 'engine starting'}
            </Badge>
            <Button variant="secondary" size="sm" onClick={resetForm} disabled={!dirty}>
              <RotateCcw className="h-3.5 w-3.5" /> Revert
            </Button>
            <Button size="sm" onClick={() => void save()} loading={saving} disabled={!dirty}>
              <Save className="h-3.5 w-3.5" /> Save config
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
        <div className="space-y-4 xl:col-span-2">
          <Card>
            <CardHeader
              title={
                <span className="flex items-center gap-2">
                  <Settings2 className="h-4 w-4 text-accent-400" /> Live algorithm configuration
                </span>
              }
              subtitle="Used by the live engine only. Backtests keep their own preset."
              action={dirty ? <Badge tone="warn">unsaved changes</Badge> : <Badge tone="neutral">saved</Badge>}
            />
            <CardBody className="space-y-5">
              <div className="grid gap-3 sm:grid-cols-2">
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
              </div>

              <Field label="Timeframes" hint="closed candles only">
                <div className="flex flex-wrap gap-2">
                  {TIMEFRAMES.map((timeframe) => {
                    const active = form.timeframes.includes(timeframe)
                    return (
                      <button
                        key={timeframe}
                        type="button"
                        onClick={() => toggleTimeframe(timeframe)}
                        className={cn(
                          'flex items-center gap-1.5 rounded-xl border px-3 py-1.5 text-xs font-semibold transition',
                          active
                            ? 'border-accent-500/40 bg-accent-500/10 text-accent-400'
                            : 'border-white/[0.08] text-slate-400 hover:border-white/20',
                        )}
                      >
                        {active && <Check className="h-3 w-3" />}
                        {timeframe}
                      </button>
                    )
                  })}
                </div>
              </Field>

              <div className="grid gap-3 sm:grid-cols-2">
                <Field label="Entry sensitivity">
                  <Select
                    value={form.entrySensitivity}
                    onChange={(event) => update('entrySensitivity', event.target.value as 'regular' | 'high')}
                  >
                    <option value="regular">Regular — enter the 20…30 band</option>
                    <option value="high">High — cross beyond ±30</option>
                  </Select>
                </Field>
                <Field label="Exit sensitivity">
                  <Select
                    value={form.exitSensitivity}
                    onChange={(event) => update('exitSensitivity', event.target.value as 'regular' | 'extreme')}
                  >
                    <option value="regular">Regular — wait for reverted-colour candle</option>
                    <option value="extreme">Extreme — exit on first opposite-extreme touch</option>
                  </Select>
                </Field>
              </div>
              <div className="grid gap-3 sm:grid-cols-2">
                <Field label="Model evaluation">
                  <Select
                    value={form.dataMode}
                    onChange={(event) => update('dataMode', event.target.value as CalculationMode)}
                  >
                    <option value="candle_close">Candle Close — confirmed candles only</option>
                    <option value="realtime">Real-Time — recalculate on every tick</option>
                  </Select>
                </Field>
              </div>

              <div>
                <div className="mb-2 text-[11px] font-semibold uppercase tracking-[0.09em] text-slate-500">
                  Indicators
                </div>
                <div className="grid gap-3 sm:grid-cols-2">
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
                  <Field label="CT MA type">
                    <Select
                      value={form.ctMaType}
                      onChange={(event) => update('ctMaType', event.target.value as 'SMA' | 'EMA')}
                    >
                      <option value="SMA">SMA</option>
                      <option value="EMA">EMA</option>
                    </Select>
                  </Field>
                </div>
              </div>

              <div>
                <div className="mb-2 text-[11px] font-semibold uppercase tracking-[0.09em] text-slate-500">
                  Extreme bands
                </div>
                <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
                  <Field label="Upper band">
                    <Input
                      type="number"
                      step="any"
                      value={form.upperBand}
                      onChange={(event) => update('upperBand', event.target.value)}
                    />
                  </Field>
                  <Field label="Upper extreme">
                    <Input
                      type="number"
                      step="any"
                      value={form.upperExtreme}
                      onChange={(event) => update('upperExtreme', event.target.value)}
                    />
                  </Field>
                  <Field label="Lower band">
                    <Input
                      type="number"
                      step="any"
                      value={form.lowerBand}
                      onChange={(event) => update('lowerBand', event.target.value)}
                    />
                  </Field>
                  <Field label="Lower extreme">
                    <Input
                      type="number"
                      step="any"
                      value={form.lowerExtreme}
                      onChange={(event) => update('lowerExtreme', event.target.value)}
                    />
                  </Field>
                </div>
                <p className="mt-2 text-[11px] leading-relaxed text-slate-500">
                  Entry sensitivity controls only how a setup is entered: regular requires the oscillator to <em>enter</em>{' '}
                  the band, high requires a complete cross beyond the extreme. Exit sensitivity is independent: extreme
                  closes on the first opposite-extreme touch, regular waits for the reverted-colour candle.
                </p>
              </div>

              <div>
                <div className="mb-2 text-[11px] font-semibold uppercase tracking-[0.09em] text-slate-500">
                  Risk
                </div>
                <div className="grid gap-3 sm:grid-cols-3">
                  <Field label="Capital">
                    <Input
                      type="number"
                      min={1}
                      step="any"
                      value={form.capital}
                      onChange={(event) => update('capital', event.target.value)}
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
                </div>
              </div>

              <div className="flex items-center justify-between gap-3 border-t border-white/[0.06] pt-4">
                <p className="text-[11px] text-slate-500">
                  Saving rebuilds all live streams from the last closed candles. Existing signals are kept.
                </p>
                <Button onClick={() => void save()} loading={saving} disabled={!dirty}>
                  <Save className="h-4 w-4" /> Save configuration
                </Button>
              </div>
            </CardBody>
          </Card>

          <Card>
            <CardHeader
              title="Exchanges"
              subtitle="Disable an exchange to stop its streams without removing configuration."
              action={<Badge tone="neutral">{exchanges.filter((item) => item.enabled).length} enabled</Badge>}
            />
            <div className="panel-divide">
              {exchanges.length === 0 ? (
                <div className="px-5 py-6 text-sm text-slate-500">No exchanges registered.</div>
              ) : (
                exchanges.map((exchange) => (
                  <div key={exchange.code} className="flex items-center justify-between gap-4 px-5 py-4">
                    <div className="flex items-center gap-3">
                      <span
                        className={cn(
                          'flex h-9 w-9 items-center justify-center rounded-xl border',
                          exchange.enabled
                            ? 'border-accent-500/25 bg-accent-500/10 text-accent-400'
                            : 'border-white/[0.08] bg-white/[0.02] text-slate-500',
                        )}
                      >
                        <RadioTower className="h-4 w-4" />
                      </span>
                      <div>
                        <div className="text-sm font-semibold text-slate-200">{exchange.name}</div>
                        <div className="text-[11px] uppercase tracking-wide text-slate-500">{exchange.code}</div>
                      </div>
                    </div>
                    <div className="flex items-center gap-3">
                      <Badge tone={exchange.enabled ? 'accent' : 'neutral'}>
                        {exchange.enabled ? 'enabled' : 'disabled'}
                      </Badge>
                      <Toggle
                        checked={exchange.enabled}
                        disabled={toggling === exchange.code}
                        onChange={() => void toggleExchange(exchange)}
                        label={`Toggle ${exchange.name}`}
                      />
                    </div>
                  </div>
                ))
              )}
            </div>
          </Card>
        </div>

        <div className="space-y-4">
          <Card>
            <CardHeader
              title="Engine status"
              subtitle={status ? `Updated ${fmtDateTime(status.serverTime)}` : 'Waiting for the engine'}
              action={<Badge tone={errorStreams.length > 0 ? 'warn' : 'accent'} dot>{status?.count ?? 0} streams</Badge>}
            />
            <CardBody className="space-y-3">
              <div className="flex items-center justify-between text-xs">
                <span className="text-slate-500">Stream manager</span>
                <span className={status?.configLoaded ? 'text-accent-400' : 'text-warn'}>
                  {status?.configLoaded ? 'config loaded' : 'initialising'}
                </span>
              </div>
              <div className="flex items-center justify-between text-xs">
                <span className="text-slate-500">Active config</span>
                <span className="font-mono text-slate-300">
                  {status?.config ? `${status.config.exchange} · ${status.config.symbol}` : '—'}
                </span>
              </div>
              <div className="flex items-center justify-between text-xs">
                <span className="text-slate-500">Timeframes</span>
                <span className="font-mono text-slate-300">{status?.config?.timeframes.join(' · ') || '—'}</span>
              </div>
              <div className="flex items-center justify-between text-xs">
                <span className="text-slate-500">Errors</span>
                <span className={errorStreams.length > 0 ? 'text-warn' : 'text-slate-300'}>{errorStreams.length}</span>
              </div>
              {errorStreams.length > 0 && (
                <div className="space-y-2 rounded-xl border border-warn/25 bg-warn/[0.06] p-3">
                  {errorStreams.slice(0, 4).map((stream) => (
                    <div key={`${stream.exchange}-${stream.symbol}-${stream.timeframe}`} className="text-[11px] text-warn/90">
                      <span className="font-mono">
                        {stream.exchange} {stream.symbol} {stream.timeframe}
                      </span>
                      <div className="text-warn/70">{stream.error}</div>
                    </div>
                  ))}
                </div>
              )}
              <div className="max-h-64 space-y-1 overflow-y-auto rounded-xl border border-white/[0.06] bg-white/[0.02] p-2">
                {(status?.streams ?? []).map((stream) => (
                  <div
                    key={`${stream.exchange}-${stream.symbol}-${stream.timeframe}`}
                    className="flex items-center justify-between gap-2 rounded-lg px-2 py-1.5 text-[11px]"
                  >
                    <span className="font-mono text-slate-400">
                      {stream.exchange} · {stream.symbol} · {stream.timeframe}
                    </span>
                    <span className="flex items-center gap-2">
                      <span className="font-mono text-slate-500">{fmtNumber(stream.price, 2)}</span>
                      {stream.marketStale && (
                        <span className="rounded-full bg-warn/15 px-1.5 py-0.5 text-[9px] font-semibold uppercase text-warn">
                          stale
                        </span>
                      )}
                      <span className={cn('rounded-full px-1.5 py-0.5 text-[9px] font-semibold uppercase', stream.hasError ? 'bg-warn/15 text-warn' : 'bg-accent-500/10 text-accent-400')}>
                        {titleCase(stream.state)}
                      </span>
                    </span>
                  </div>
                ))}
              </div>
            </CardBody>
          </Card>

          <Card>
            <CardHeader title="Runtime" subtitle="Local Docker deployment" />
            <CardBody className="space-y-1">
              <Row label="Frontend" value="http://localhost:3000" />
              <Row label="Backend API" value="http://localhost:8080" />
              <Row label="Health" value="/api/v1/health" />
              <Row label="WebSocket" value="/ws/v1/signals" />
              <Row label="Fee rate" value={`${(Number(form.feeRate) * 100).toFixed(3)}% per side`} />
              <Row label="Capital" value={fmtNumber(Number(form.capital), 2)} />
            </CardBody>
            <div className="flex flex-wrap gap-2 border-t border-white/[0.06] px-5 py-3">
              <a
                href="/api/v1/openapi.yaml"
                target="_blank"
                rel="noreferrer"
                className="inline-flex items-center gap-1 text-[11px] font-semibold text-accent-400 hover:underline"
              >
                OpenAPI spec <ExternalLink className="h-3 w-3" />
              </a>
              <a
                href="http://localhost:8080/docs"
                target="_blank"
                rel="noreferrer"
                className="inline-flex items-center gap-1 text-[11px] font-semibold text-slate-400 hover:text-slate-200"
              >
                Swagger UI <ExternalLink className="h-3 w-3" />
              </a>
            </div>
          </Card>

          <Card>
            <CardHeader
              title={
                <span className="flex items-center gap-2">
                  <Radio className="h-4 w-4 text-accent-400" /> Forward-only generation
                </span>
              }
              subtitle="Historical candles warm the indicators only; signals start after the boundary."
              action={
                session ? (
                  <Badge tone={session.status === 'ready' ? 'accent' : 'warn'} dot>
                    {session.status}
                  </Badge>
                ) : undefined
              }
            />
            <CardBody className="space-y-1">
              <Row label="Session" value={session ? session.sessionId.slice(0, 8) : '—'} />
              <Row label="Started" value={session ? fmtDateTime(session.startedAt) : '—'} />
              <Row label="Ready at" value={session?.readyAt ? fmtDateTime(session.readyAt) : 'initialising'} />
              <Row label="Signals from" value={session?.signalStartAt ? fmtDateTime(session.signalStartAt) : '—'} />
              <Row label="Warm-up candles" value={session ? String(session.warmupCandles) : '—'} />
              <Row
                label="Streams ready"
                value={session ? `${session.readyCount} / ${session.count}` : '—'}
              />
              <Row label="Recovered trade" value={session?.recovered ? 'yes — resumed, not re-signalled' : 'none'} />
              {session && session.streams.length > 0 && (
                <div className="max-h-56 space-y-1 overflow-y-auto pt-2">
                  {session.streams.map((stream) => (
                    <div
                      key={`${stream.exchange}-${stream.symbol}-${stream.timeframe}`}
                      className="rounded-lg border border-white/[0.05] bg-white/[0.02] px-2 py-1.5 text-[11px]"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className="font-mono text-slate-400">
                          {stream.exchange} · {stream.symbol} · {stream.timeframe}
                        </span>
                        <span
                          className={cn(
                            'rounded-full px-1.5 py-0.5 text-[9px] font-semibold uppercase',
                            stream.ready
                              ? 'bg-accent-500/10 text-accent-400'
                              : stream.phase === 'failed'
                                ? 'bg-bear/15 text-bear'
                                : 'bg-warn/15 text-warn',
                          )}
                        >
                          {stream.ready ? 'ready' : stream.phase}
                        </span>
                      </div>
                      <div className="mt-0.5 text-[10px] text-slate-600">
                        first eligible candle{' '}
                        {stream.firstEligibleCandleOpen ? fmtDateTime(stream.firstEligibleCandleOpen) : '—'}
                        {stream.awaitingFirstCandle && ' · waiting'}
                      </div>
                      {stream.error && <div className="text-[10px] text-bear/80">{stream.error}</div>}
                    </div>
                  ))}
                </div>
              )}
            </CardBody>
          </Card>

          <Card>
            <CardHeader title="Data integrity" subtitle="How the engine avoids lookahead" />
            <CardBody className="space-y-3 text-[11px] leading-relaxed text-slate-400">
              <div className="flex gap-2">
                <ShieldCheck className="mt-0.5 h-3.5 w-3.5 shrink-0 text-accent-400" />
                Only closed candles are evaluated. The open candle is shown for context and can raise a provisional exit
                alert, but it never confirms an entry or exit.
              </div>
              <div className="flex gap-2">
                <Database className="mt-0.5 h-3.5 w-3.5 shrink-0 text-info" />
                Invalidated setups and every lifecycle event are persisted, so nothing is discarded when a setup fails
                to confirm.
              </div>
              <div className="flex gap-2">
                <Radio className="mt-0.5 h-3.5 w-3.5 shrink-0 text-accent-400" />
                Startup is forward-only: historical candles initialize RSI, Heikin Ashi, moving averages and CT Volume,
                but they are never replayed through the signal state machine. Signals begin with the first candle that
                closes after the engine became ready.
              </div>
              <div className="flex gap-2">
                <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-warn" />
                Changing live parameters applies to future evaluation. Existing signals keep the config snapshot that
                produced them.
              </div>
            </CardBody>
          </Card>
        </div>
      </div>
    </>
  )
}

function Row({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex items-center justify-between gap-3 py-1 text-xs">
      <span className="text-slate-500">{label}</span>
      <span className="font-mono tabular-nums text-slate-300">{value}</span>
    </div>
  )
}
