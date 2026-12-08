import { useCallback, useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Filter, Radio, RefreshCw, ShieldCheck, X } from 'lucide-react'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import { fmtDateTime, fmtNumber, fmtPct, fmtSigned, pnlTone, timeAgo } from '@/lib/format'
import type { Signal, SignalHistoryInfo, SignalScope, SignalSummary, Timeframe } from '@/lib/types'
import { SignalTable } from '@/components/SignalTable'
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
} from '@/components/ui'

const PAGE_SIZE = 25
const STATUSES = [
  'EXTREME_DETECTED',
  'WAITING_REVERSAL',
  'WAITING_CONFIRMATION',
  'CONFIRMED',
  'ACTIVE',
  'COMPLETED',
  'INVALIDATED',
]
const TIMEFRAMES: Timeframe[] = ['1m', '5m', '15m']

interface Filters {
  exchange: string
  symbol: string
  timeframe: string
  entrySensitivity: string
  exitSensitivity: string
  direction: string
  status: string
  from: string
  to: string
}

const emptyFilters: Filters = {
  exchange: '',
  symbol: '',
  timeframe: '',
  entrySensitivity: '',
  exitSensitivity: '',
  direction: '',
  status: '',
  from: '',
  to: '',
}

function filterParams(filters: Filters, scope: SignalScope, sessionId: string) {
  return {
    scope,
    sessionId: scope === 'session' ? sessionId : undefined,
    exchange: filters.exchange || undefined,
    symbol: filters.symbol || undefined,
    timeframe: filters.timeframe || undefined,
    entrySensitivity: filters.entrySensitivity || undefined,
    exitSensitivity: filters.exitSensitivity || undefined,
    direction: filters.direction || undefined,
    status: filters.status || undefined,
    from: filters.from ? new Date(filters.from).toISOString() : undefined,
    to: filters.to ? new Date(filters.to).toISOString() : undefined,
  }
}

function fmtDuration(seconds: number | null | undefined): string {
  if (seconds === null || seconds === undefined || Number.isNaN(seconds) || seconds <= 0) return '—'
  if (seconds < 60) return `${Math.round(seconds)}s`
  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) return `${minutes}m ${Math.round(seconds % 60)}s`
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return `${hours}h ${minutes % 60}m`
  return `${Math.floor(hours / 24)}d ${hours % 24}h`
}

function Stat({ label, value, tone = 'neutral' }: { label: string; value: string; tone?: 'neutral' | 'bull' | 'bear' | 'warn' }) {
  return (
    <div className="min-w-0 rounded-xl border border-white/[0.06] bg-white/[0.02] p-3">
      <div className="truncate text-[10px] font-semibold uppercase tracking-[0.08em] text-slate-600">{label}</div>
      <div
        className={cn(
          'mt-1 truncate font-mono text-sm tabular-nums sm:text-base',
          tone === 'bull' ? 'text-bull' : tone === 'bear' ? 'text-bear' : tone === 'warn' ? 'text-warn' : 'text-slate-200',
        )}
      >
        {value}
      </div>
    </div>
  )
}

export function SignalsPage() {
  const navigate = useNavigate()
  const [filters, setFilters] = useState<Filters>(emptyFilters)
  const [applied, setApplied] = useState<Filters>(emptyFilters)
  const [signals, setSignals] = useState<Signal[]>([])
  const [summary, setSummary] = useState<SignalSummary | null>(null)
  const [total, setTotal] = useState(0)
  const [offset, setOffset] = useState(0)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [loadedAt, setLoadedAt] = useState('')
  const [registrySymbols, setRegistrySymbols] = useState<string[]>([])
  const [scope, setScope] = useState<SignalScope>('forward')
  const [history, setHistory] = useState<SignalHistoryInfo | null>(null)

  useEffect(() => {
    api
      .markets()
      .then((response) => setRegistrySymbols(response.data.map((market) => market.symbol)))
      .catch(() => {
        // The registry is a convenience; the table still works without it.
      })
  }, [])

  useEffect(() => {
    api
      .signalHistoryInfo()
      .then((response) => setHistory(response.data))
      .catch(() => {
        // The banner is informational; the table still works without it.
      })
  }, [loadedAt])

  const load = useCallback(
    async (nextFilters: Filters, nextOffset: number, nextScope: SignalScope) => {
      setLoading(true)
      setError('')
      const params = filterParams(nextFilters, nextScope, history?.session.sessionId ?? '')
      try {
        const [list, summaryResponse] = await Promise.all([
          api.signals({ ...params, limit: PAGE_SIZE, offset: nextOffset }),
          api.signalsSummary(params),
        ])
        setSignals(list.data ?? [])
        setTotal(list.total)
        setSummary(summaryResponse.data)
        setLoadedAt(new Date().toISOString())
      } catch (err) {
        setError(err instanceof Error ? err.message : 'Failed to load signals')
      } finally {
        setLoading(false)
      }
    },
    [history?.session.sessionId],
  )

  useEffect(() => {
    void load(applied, offset, scope)
  }, [applied, offset, scope, load])

  const activeFilterCount = useMemo(
    () => Object.values(applied).filter((value) => value !== '').length,
    [applied],
  )

  const apply = () => {
    setOffset(0)
    setApplied(filters)
  }

  const reset = () => {
    setFilters(emptyFilters)
    setApplied(emptyFilters)
    setOffset(0)
  }

  const pages = Math.max(1, Math.ceil(total / PAGE_SIZE))
  const page = Math.floor(offset / PAGE_SIZE) + 1

  const pnlToneValue = pnlTone(summary?.totalRealizedPnl ?? 0)

  return (
    <>
      <SectionTitle
        title="Signal history"
        subtitle="Every setup is persisted — including invalidated ones — with its full lifecycle event log."
        action={
          <div className="flex flex-wrap items-center gap-2">
            <Badge tone="neutral">{total} signals</Badge>
            <Button variant="secondary" size="sm" onClick={() => void load(applied, offset, scope)} loading={loading}>
              <RefreshCw className="h-3.5 w-3.5" /> Refresh
            </Button>
          </div>
        }
      />

      <Card>
        <CardHeader
          title={
            <span className="flex items-center gap-2">
              <Filter className="h-3.5 w-3.5 text-slate-500" /> Filters
            </span>
          }
          subtitle="Optional filters applied server-side to both the summary and the table. All dates default to open-ended."
          action={
            activeFilterCount > 0 ? (
              <Button variant="ghost" size="sm" onClick={reset}>
                <X className="h-3.5 w-3.5" /> Clear ({activeFilterCount})
              </Button>
            ) : undefined
          }
        />
        <CardBody>
          <form
            className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4"
            onSubmit={(event) => {
              event.preventDefault()
              apply()
            }}
          >
            <Field label="Exchange">
              <Select
                value={filters.exchange}
                onChange={(event) => setFilters({ ...filters, exchange: event.target.value })}
              >
                <option value="">All exchanges</option>
                <option value="binance">Binance</option>
                <option value="bybit">Bybit</option>
                <option value="okx">OKX</option>
              </Select>
            </Field>
            <Field label="Symbol">
              <Select
                value={filters.symbol}
                onChange={(event) => setFilters({ ...filters, symbol: event.target.value })}
              >
                <option value="">All symbols</option>
                {[...new Set([...registrySymbols, ...(filters.symbol ? [filters.symbol] : [])])]
                  .sort()
                  .map((symbol) => (
                    <option key={symbol} value={symbol}>
                      {symbol}
                    </option>
                  ))}
              </Select>
            </Field>
            <Field label="Timeframe">
              <Select
                value={filters.timeframe}
                onChange={(event) => setFilters({ ...filters, timeframe: event.target.value })}
              >
                <option value="">All timeframes</option>
                {TIMEFRAMES.map((tf) => (
                  <option key={tf} value={tf}>
                    {tf}
                  </option>
                ))}
              </Select>
            </Field>
            <Field label="Entry sensitivity">
              <Select
                value={filters.entrySensitivity}
                onChange={(event) => setFilters({ ...filters, entrySensitivity: event.target.value })}
              >
                <option value="">Any entry sensitivity</option>
                <option value="regular">Regular</option>
                <option value="high">High</option>
              </Select>
            </Field>
            <Field label="Exit sensitivity">
              <Select
                value={filters.exitSensitivity}
                onChange={(event) => setFilters({ ...filters, exitSensitivity: event.target.value })}
              >
                <option value="">Any exit sensitivity</option>
                <option value="regular">Regular</option>
                <option value="extreme">Extreme</option>
              </Select>
            </Field>
            <Field label="Direction">
              <Select
                value={filters.direction}
                onChange={(event) => setFilters({ ...filters, direction: event.target.value })}
              >
                <option value="">Long & short</option>
                <option value="LONG">Long</option>
                <option value="SHORT">Short</option>
              </Select>
            </Field>
            <Field label="Status">
              <Select
                value={filters.status}
                onChange={(event) => setFilters({ ...filters, status: event.target.value })}
              >
                <option value="">Any status</option>
                {STATUSES.map((status) => (
                  <option key={status} value={status}>
                    {status.replace(/_/g, ' ')}
                  </option>
                ))}
              </Select>
            </Field>
            <Field label="From" hint="device time · optional">
              <Input
                type="datetime-local"
                value={filters.from}
                onChange={(event) => setFilters({ ...filters, from: event.target.value })}
              />
            </Field>
            <Field label="To" hint="device time · optional">
              <Input
                type="datetime-local"
                value={filters.to}
                onChange={(event) => setFilters({ ...filters, to: event.target.value })}
              />
            </Field>
            <div className="flex items-end gap-2 sm:col-span-2 lg:col-span-3 xl:col-span-4">
              <Button type="submit" size="md">
                Apply filters
              </Button>
              <Button type="button" variant="ghost" size="md" onClick={reset}>
                Reset
              </Button>
            </div>
          </form>
        </CardBody>
      </Card>

      {error && (
        <div className="rounded-xl border border-bear/25 bg-bear/[0.07] px-4 py-3 text-sm text-bear">{error}</div>
      )}

      <Card>
        <CardHeader
          title={
            <span className="flex items-center gap-2">
              <Radio className="h-3.5 w-3.5 text-accent-400" /> Forward-only generation
            </span>
          }
          subtitle="Historical candles only warm the indicators. A signal is recorded only from a market event that happens after the engine became ready."
          action={
            <div className="flex items-center gap-2">
              {history && (
                <Badge tone={history.session.status === 'ready' ? 'accent' : 'warn'} dot>
                  {history.session.status === 'ready' ? 'engine ready' : history.session.status}
                </Badge>
              )}
              <Select value={scope} onChange={(event) => setScope(event.target.value as SignalScope)}>
                <option value="forward">Forward only</option>
                <option value="all">All records</option>
                <option value="legacy">Pre-policy records</option>
                <option value="session">This session</option>
              </Select>
            </div>
          }
        />
        <CardBody className="space-y-3">
          <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
            <Stat label="Session" value={history?.session.sessionId?.slice(0, 8) ?? '—'} />
            <Stat
              label="Signals from"
              value={history?.session.signalStartAt ? fmtDateTime(history.session.signalStartAt) : '—'}
            />
            <Stat label="Forward signals" value={fmtNumber(history?.forwardSignals ?? 0, 0)} tone="bull" />
            <Stat
              label="Pre-policy"
              value={fmtNumber(history?.legacySignals ?? 0, 0)}
              tone={(history?.legacySignals ?? 0) > 0 ? 'warn' : 'neutral'}
            />
          </div>
          {scope === 'forward' && (
            <div className="flex gap-2 rounded-xl border border-accent-500/20 bg-accent-500/[0.05] p-3 text-[11px] leading-relaxed text-slate-400">
              <ShieldCheck className="mt-0.5 h-3.5 w-3.5 shrink-0 text-accent-400" />
              <span>
                Showing only signals generated by this application after its startup boundary.
                {(history?.legacySignals ?? 0) > 0 && (
                  <>
                    {' '}
                    {history?.legacySignals} older record{history?.legacySignals === 1 ? '' : 's'} produced before
                    forward-only generation {history?.legacySignals === 1 ? 'is' : 'are'} preserved but hidden here —
                    switch to “Pre-policy records” to inspect {history?.legacySignals === 1 ? 'it' : 'them'}.
                  </>
                )}
              </span>
            </div>
          )}
          {scope === 'legacy' && (
            <div className="rounded-xl border border-warn/25 bg-warn/[0.06] p-3 text-[11px] leading-relaxed text-warn/90">
              These rows predate the forward-only policy. They were reconstructed from historical candles during an
              earlier startup and are kept for audit only — they are not live-generated signals.
            </div>
          )}
        </CardBody>
      </Card>

      <Card>
        <CardHeader
          title="Filtered summary"
          subtitle="Exactly the same dataset as the table. Open setups are excluded from completed-trade metrics."
          action={
            <span className="text-[11px] text-slate-500">
              {loadedAt ? `updated ${timeAgo(loadedAt)}` : '—'}
            </span>
          }
        />
        <CardBody>
          {summary ? (
            <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5">
              <Stat label="Total signals" value={fmtNumber(summary.totalSignals, 0)} />
              <Stat label="Confirmed entries" value={fmtNumber(summary.confirmedEntries, 0)} />
              <Stat label="Completed trades" value={fmtNumber(summary.completed, 0)} />
              <Stat label="Open" value={fmtNumber(summary.open, 0)} tone={summary.open > 0 ? 'warn' : 'neutral'} />
              <Stat label="Wins" value={fmtNumber(summary.wins, 0)} tone="bull" />
              <Stat label="Losses" value={fmtNumber(summary.losses, 0)} tone="bear" />
              <Stat label="Win rate" value={fmtPct(summary.winRate)} />
              <Stat
                label="Realized PnL"
                value={fmtSigned(summary.totalRealizedPnl)}
                tone={pnlToneValue === 'bull' ? 'bull' : pnlToneValue === 'bear' ? 'bear' : 'neutral'}
              />
              <Stat label="Avg realized PnL" value={fmtSigned(summary.averageRealizedPnl)} />
              <Stat label="Total fees" value={fmtNumber(summary.totalFees, 2)} />
              <Stat label="Avg win" value={fmtSigned(summary.averageWin)} tone="bull" />
              <Stat label="Avg loss" value={fmtSigned(summary.averageLoss)} tone="bear" />
              <Stat label="Avg duration" value={fmtDuration(summary.averageDurationSec)} />
              <Stat label="Long / short" value={`${summary.longSignals} / ${summary.shortSignals}`} />
              <Stat label="Liquidated" value={fmtNumber(summary.liquidated, 0)} tone={summary.liquidated > 0 ? 'bear' : 'neutral'} />
            </div>
          ) : (
            <div className="flex items-center justify-center gap-2 py-6 text-sm text-slate-500">
              <Spinner /> Calculating summary…
            </div>
          )}
        </CardBody>
      </Card>

      <Card>
        <CardHeader
          title="Setups"
          subtitle={`Page ${page} of ${pages}`}
          action={
            <div className="flex items-center gap-2">
              <Button
                variant="outline"
                size="sm"
                disabled={offset === 0 || loading}
                onClick={() => setOffset(Math.max(0, offset - PAGE_SIZE))}
              >
                Previous
              </Button>
              <Button
                variant="outline"
                size="sm"
                disabled={offset + PAGE_SIZE >= total || loading}
                onClick={() => setOffset(offset + PAGE_SIZE)}
              >
                Next
              </Button>
            </div>
          }
        />
        {loading ? (
          <div className="flex items-center justify-center gap-2 py-16 text-sm text-slate-500">
            <Spinner /> Loading signals…
          </div>
        ) : (
          <SignalTable
            signals={signals}
            onSelect={(signal) => navigate(`/signals/${signal.id}`)}
            emptyTitle="No signals match these filters"
            emptyDescription="Try widening the time range or clearing the exchange, sensitivity, direction or status filter."
          />
        )}
        <div className="flex flex-wrap items-center justify-between gap-3 border-t border-white/[0.05] px-4 py-3 text-[11px] text-slate-500">
          <span>
            Showing {signals.length === 0 ? 0 : offset + 1}–{offset + signals.length} of {total}
          </span>
          <span className={cn('font-mono', loading && 'animate-pulseSoft')}>limit {PAGE_SIZE} · offset {offset}</span>
        </div>
      </Card>
    </>
  )
}
