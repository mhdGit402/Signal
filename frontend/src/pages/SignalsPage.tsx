import { useCallback, useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Filter, RefreshCw, Search, X } from 'lucide-react'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import type { Signal, Timeframe } from '@/lib/types'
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
  sensitivity: string
  direction: string
  status: string
  from: string
  to: string
}

const emptyFilters: Filters = {
  exchange: '',
  symbol: '',
  timeframe: '',
  sensitivity: '',
  direction: '',
  status: '',
  from: '',
  to: '',
}

export function SignalsPage() {
  const navigate = useNavigate()
  const [filters, setFilters] = useState<Filters>(emptyFilters)
  const [applied, setApplied] = useState<Filters>(emptyFilters)
  const [signals, setSignals] = useState<Signal[]>([])
  const [total, setTotal] = useState(0)
  const [offset, setOffset] = useState(0)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  const load = useCallback(
    async (nextFilters: Filters, nextOffset: number) => {
      setLoading(true)
      setError('')
      try {
        const response = await api.signals({
          exchange: nextFilters.exchange || undefined,
          symbol: nextFilters.symbol || undefined,
          timeframe: nextFilters.timeframe || undefined,
          sensitivity: nextFilters.sensitivity || undefined,
          direction: nextFilters.direction || undefined,
          status: nextFilters.status || undefined,
          from: nextFilters.from ? new Date(nextFilters.from).toISOString() : undefined,
          to: nextFilters.to ? new Date(nextFilters.to).toISOString() : undefined,
          limit: PAGE_SIZE,
          offset: nextOffset,
        })
        setSignals(response.data ?? [])
        setTotal(response.total)
      } catch (err) {
        setError(err instanceof Error ? err.message : 'Failed to load signals')
      } finally {
        setLoading(false)
      }
    },
    [],
  )

  useEffect(() => {
    void load(applied, offset)
  }, [applied, offset, load])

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

  return (
    <>
      <SectionTitle
        title="Signal history"
        subtitle="Every setup is persisted — including invalidated ones — with its full lifecycle event log."
        action={
          <div className="flex items-center gap-2">
            <Badge tone="neutral">{total} signals</Badge>
            <Button variant="secondary" size="sm" onClick={() => void load(applied, offset)} loading={loading}>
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
          subtitle="Filters are applied server-side against the persisted signal records."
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
            className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4"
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
              <div className="relative">
                <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-500" />
                <Input
                  className="pl-9"
                  placeholder="BTCUSDT"
                  value={filters.symbol}
                  onChange={(event) => setFilters({ ...filters, symbol: event.target.value.toUpperCase() })}
                />
              </div>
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
            <Field label="Sensitivity">
              <Select
                value={filters.sensitivity}
                onChange={(event) => setFilters({ ...filters, sensitivity: event.target.value })}
              >
                <option value="">Any sensitivity</option>
                <option value="regular">Regular</option>
                <option value="high">High</option>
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
            <Field label="From" hint="local time">
              <Input
                type="datetime-local"
                value={filters.from}
                onChange={(event) => setFilters({ ...filters, from: event.target.value })}
              />
            </Field>
            <Field label="To" hint="local time">
              <Input
                type="datetime-local"
                value={filters.to}
                onChange={(event) => setFilters({ ...filters, to: event.target.value })}
              />
            </Field>
            <div className="flex items-end gap-2 sm:col-span-2 lg:col-span-4">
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
            emptyDescription="Try widening the time range or clearing the exchange, direction or status filter."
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
