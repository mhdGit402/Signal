import { useEffect, useMemo, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { ArrowLeft, ArrowRight, CircleDot, Flag, ShieldAlert } from 'lucide-react'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import {
  directionTone,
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
import type { Candle, Signal, SignalEvent } from '@/lib/types'
import { StateMachine } from '@/components/StateMachine'
import { Badge, Button, Card, CardBody, CardHeader, EmptyState, KeyValue, Spinner } from '@/components/ui'

function eventTone(event: SignalEvent): string {
  if (event.eventType.includes('INVALIDATED')) return 'text-bear bg-bear/10 border-bear/25'
  if (event.eventType === 'COMPLETED') return 'text-info bg-info/10 border-info/25'
  if (event.eventType.includes('CONFIRMED') || event.eventType.includes('ENTRY')) {
    return 'text-accent-400 bg-accent-500/10 border-accent-500/25'
  }
  if (event.eventType.includes('EXIT')) return 'text-warn bg-warn/10 border-warn/25'
  return 'text-slate-300 bg-white/[0.04] border-white/10'
}

function OHLC({ candle, label }: { candle?: Candle; label: string }) {
  if (!candle) {
    return (
      <div className="rounded-xl border border-dashed border-white/[0.08] p-3 text-xs text-slate-600">
        {label} candle not recorded
      </div>
    )
  }
  return (
    <div className="rounded-xl border border-white/[0.07] bg-white/[0.02] p-3">
      <div className="mb-2 flex items-center justify-between">
        <span className="text-[10px] font-semibold uppercase tracking-[0.09em] text-slate-500">{label} candle</span>
        <span className="text-[10px] text-slate-600">{fmtDateTime(candle.openTime)}</span>
      </div>
      <div className="grid grid-cols-2 gap-x-4 gap-y-1 font-mono text-[11px] tabular-nums">
        <span className="text-slate-500">O <span className="text-slate-300">{fmtPrice(candle.open)}</span></span>
        <span className="text-slate-500">H <span className="text-slate-300">{fmtPrice(candle.high)}</span></span>
        <span className="text-slate-500">L <span className="text-slate-300">{fmtPrice(candle.low)}</span></span>
        <span className="text-slate-500">C <span className="text-slate-300">{fmtPrice(candle.close)}</span></span>
        <span className="col-span-2 text-slate-500">V <span className="text-slate-300">{fmtNumber(candle.volume, 2)}</span></span>
      </div>
    </div>
  )
}

export function SignalDetailPage() {
  const { id = '' } = useParams()
  const navigate = useNavigate()
  const [signal, setSignal] = useState<Signal | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  useEffect(() => {
    let active = true
    setLoading(true)
    setError('')
    api
      .signal(id)
      .then((response) => {
        if (active) setSignal(response.data)
      })
      .catch((err: unknown) => {
        if (active) setError(err instanceof Error ? err.message : 'Failed to load signal')
      })
      .finally(() => {
        if (active) setLoading(false)
      })
    return () => {
      active = false
    }
  }, [id])

  const pnl = useMemo(() => {
    if (!signal) return undefined
    return signal.realizedPnl ?? signal.unrealizedPnl
  }, [signal])

  if (loading) {
    return (
      <div className="flex h-[40vh] items-center justify-center gap-2 text-sm text-slate-400">
        <Spinner /> Loading signal…
      </div>
    )
  }

  if (error || !signal) {
    return (
      <EmptyState
        title="Signal not found"
        description={error || 'The signal may have been removed, or the identifier is invalid.'}
        action={
          <Button variant="secondary" size="sm" onClick={() => navigate('/signals')}>
            <ArrowLeft className="h-3.5 w-3.5" /> Back to history
          </Button>
        }
      />
    )
  }

  const dirTone = directionTone(signal.direction)
  const priceMove =
    signal.entryPrice !== undefined && signal.exitPrice !== undefined
      ? ((signal.exitPrice - signal.entryPrice) / signal.entryPrice) * 100 * (signal.direction === 'SHORT' ? -1 : 1)
      : undefined

  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <Button variant="ghost" size="sm" onClick={() => navigate(-1)}>
            <ArrowLeft className="h-3.5 w-3.5" /> Back
          </Button>
          <div className="flex items-center gap-2">
            <Badge tone={dirTone} dot>
              {signal.direction}
            </Badge>
            <Badge tone={statusTone(signal.status)}>{titleCase(signal.status)}</Badge>
            <Badge tone="neutral">entry {signal.entrySensitivity}</Badge>
            <Badge tone="neutral">exit {signal.exitSensitivity}</Badge>
          </div>
        </div>
        <div className="font-mono text-[11px] text-slate-500">{signal.id}</div>
      </div>

      <Card>
        <CardBody className="flex flex-wrap items-end justify-between gap-6">
          <div>
            <div className="text-[11px] font-semibold uppercase tracking-[0.12em] text-slate-500">
              {signal.exchange.toUpperCase()} · {signal.symbol} · {signal.timeframe}
            </div>
            <div className="mt-1 flex items-end gap-3">
              <span className="font-mono text-3xl font-semibold tabular-nums text-white">
                {signal.direction === 'LONG' ? '+' : '−'}
                {fmtNumber(signal.extremeValue, 2)}
              </span>
              <span className="mb-1 text-xs text-slate-500">HARSI extreme at entry setup</span>
            </div>
            <div className="mt-1 text-xs text-slate-500">
              Extreme zone <span className="text-slate-300">{signal.extremeZone}</span> · detected{' '}
              {fmtDateTime(signal.extremeTime)} ({timeAgo(signal.extremeTime)})
            </div>
          </div>
          <div className="grid grid-cols-2 gap-4 sm:grid-cols-4">
            <div>
              <div className="text-[10px] font-semibold uppercase tracking-[0.09em] text-slate-600">Entry</div>
              <div className="mt-0.5 font-mono text-sm tabular-nums text-slate-200">{fmtPrice(signal.entryPrice)}</div>
            </div>
            <div>
              <div className="text-[10px] font-semibold uppercase tracking-[0.09em] text-slate-600">Exit</div>
              <div className="mt-0.5 font-mono text-sm tabular-nums text-slate-200">{fmtPrice(signal.exitPrice)}</div>
            </div>
            <div>
              <div className="text-[10px] font-semibold uppercase tracking-[0.09em] text-slate-600">PnL</div>
              <div
                className={cn(
                  'mt-0.5 font-mono text-sm tabular-nums',
                  pnlTone(pnl) === 'bull' ? 'text-bull' : pnlTone(pnl) === 'bear' ? 'text-bear' : 'text-slate-200',
                )}
              >
                {fmtSigned(pnl)} {signal.pnlPct !== undefined && `(${fmtPct(signal.pnlPct)})`}
              </div>
            </div>
            <div>
              <div className="text-[10px] font-semibold uppercase tracking-[0.09em] text-slate-600">Duration</div>
              <div className="mt-0.5 font-mono text-sm tabular-nums text-slate-200">
                {signal.exitTime
                  ? `${Math.max(1, Math.round((new Date(signal.exitTime).getTime() - new Date(signal.extremeTime).getTime()) / 60000))}m`
                  : 'live'}
              </div>
            </div>
          </div>
        </CardBody>
      </Card>

      <div className="grid gap-4 xl:grid-cols-3">
        <div className="space-y-4 xl:col-span-2">
          <Card>
            <CardHeader title="Lifecycle" subtitle="The exact state machine path for this setup" />
            <CardBody>
              <StateMachine state={signal.state} status={signal.status} />
            </CardBody>
          </Card>

          <Card>
            <CardHeader
              title="Event timeline"
              subtitle="Persisted transitions, including transient detections"
              action={<Badge tone="neutral">{signal.events?.length ?? 0} events</Badge>}
            />
            <div className="panel-divide">
              {(signal.events?.length ?? 0) === 0 ? (
                <div className="px-5 py-8 text-center text-sm text-slate-500">No events recorded for this signal.</div>
              ) : (
                signal.events!.map((event, index) => (
                  <div key={event.id ?? `${event.eventType}-${index}`} className="flex gap-3 px-5 py-3">
                    <div className="flex flex-col items-center">
                      <span className={cn('mt-1 flex h-6 w-6 items-center justify-center rounded-full border', eventTone(event))}>
                        {event.eventType === 'COMPLETED' ? (
                          <Flag className="h-3 w-3" />
                        ) : (
                          <CircleDot className="h-3 w-3" />
                        )}
                      </span>
                      {index < (signal.events?.length ?? 0) - 1 && <span className="mt-1 w-px flex-1 bg-white/[0.07]" />}
                    </div>
                    <div className="min-w-0 flex-1 pb-1">
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <span className="text-xs font-semibold uppercase tracking-[0.06em] text-slate-200">
                          {titleCase(event.eventType)}
                        </span>
                        <span className="font-mono text-[10px] text-slate-500">{fmtDateTime(event.candleTime)}</span>
                      </div>
                      {(event.fromState || event.toState) && (
                        <div className="mt-0.5 flex items-center gap-1.5 font-mono text-[10px] text-slate-500">
                          <span>{event.fromState || '—'}</span>
                          <ArrowRight className="h-2.5 w-2.5" />
                          <span>{event.toState || '—'}</span>
                        </div>
                      )}
                      {event.message && <div className="mt-1 text-[11px] leading-relaxed text-slate-400">{event.message}</div>}
                      {(event.price !== undefined || event.oscillatorValue !== undefined) && (
                        <div className="mt-1 flex gap-3 font-mono text-[10px] text-slate-500">
                          {event.price !== undefined && <span>price {fmtPrice(event.price)}</span>}
                          {event.oscillatorValue !== undefined && <span>osc {fmtSigned(event.oscillatorValue, 2)}</span>}
                        </div>
                      )}
                    </div>
                  </div>
                ))
              )}
            </div>
          </Card>

          <Card>
            <CardHeader title="Candles" subtitle="Entry and exit confirmation bars" />
            <CardBody className="grid gap-3 sm:grid-cols-2">
              <OHLC candle={signal.entryCandle} label="Entry" />
              <OHLC candle={signal.exitCandle} label="Exit" />
              <OHLC candle={signal.extremeCandle} label="Extreme" />
              <OHLC candle={signal.reversalCandle} label="Reversal" />
            </CardBody>
          </Card>
        </div>

        <div className="space-y-4">
          <Card>
            <CardHeader title="Position" subtitle="Sizing and PnL" />
            <CardBody className="space-y-1">
              <KeyValue label="Capital" value={fmtNumber(signal.capital, 2)} />
              <KeyValue label="Leverage" value={`${fmtNumber(signal.leverage, 1)}×`} />
              <KeyValue label="Margin" value={fmtNumber(signal.margin, 2)} />
              <KeyValue label="Quantity" value={fmtNumber(signal.quantity, 6)} />
              <KeyValue label="Fees" value={fmtNumber(signal.fees, 2)} />
              <KeyValue label="Entry price" value={fmtPrice(signal.entryPrice)} />
              <KeyValue label="Exit price" value={fmtPrice(signal.exitPrice)} />
              {signal.exitReason && <KeyValue label="Exit reason" value={titleCase(signal.exitReason)} />}
              <KeyValue label="Realized PnL" value={fmtSigned(signal.realizedPnl)} />
              {priceMove !== undefined && <KeyValue label="Price move" value={fmtPct(priceMove)} />}
              {signal.lastPrice !== undefined && <KeyValue label="Last price" value={fmtPrice(signal.lastPrice)} />}
            </CardBody>
          </Card>

          <Card>
            <CardHeader title="Setup metadata" subtitle="Snapshot used to produce this signal" />
            <CardBody className="space-y-1">
              <KeyValue label="RSI length" value={signal.rsiLength} />
              <KeyValue label="Open smoothing" value={signal.openSmoothing} />
              <KeyValue label="CT MA length" value={signal.ctMaLength} />
              <KeyValue label="Upper band" value={signal.upperBand} />
              <KeyValue label="Upper extreme" value={signal.upperExtreme} />
              <KeyValue label="Lower band" value={signal.lowerBand} />
              <KeyValue label="Lower extreme" value={signal.lowerExtreme} />
              <KeyValue label="Config hash" value={signal.configHash || '—'} />
            </CardBody>
          </Card>

          <Card>
            <CardHeader title="Milestones" subtitle="Timestamps for each stage" />
            <CardBody className="space-y-1">
              <KeyValue label="Extreme" value={fmtDateTime(signal.extremeTime)} />
              <KeyValue label="Reversal" value={fmtDateTime(signal.reversalTime)} />
              <KeyValue label="Entry confirmed" value={fmtDateTime(signal.entryTime)} />
              <KeyValue label="Exit extreme" value={fmtDateTime(signal.exitExtremeTime)} />
              <KeyValue label="Exit reversal" value={fmtDateTime(signal.exitReversalTime)} />
              <KeyValue label="Exit" value={fmtDateTime(signal.exitTime)} />
              <KeyValue label="Updated" value={fmtDateTime(signal.updatedAt)} />
            </CardBody>
          </Card>

          {signal.status === 'INVALIDATED' && (
            <Card className="border-bear/25 bg-bear/[0.05]">
              <CardBody>
                <div className="flex items-center gap-2 text-sm font-semibold text-bear">
                  <ShieldAlert className="h-4 w-4" /> Setup invalidated
                </div>
                <p className="mt-1 text-xs leading-relaxed text-slate-400">
                  {signal.invalidationReason ? titleCase(signal.invalidationReason) : 'The setup did not reach confirmation.'}
                </p>
                <Link to="/signals" className="mt-3 inline-flex items-center gap-1 text-xs font-semibold text-bear hover:underline">
                  Review other setups <ArrowRight className="h-3 w-3" />
                </Link>
              </CardBody>
            </Card>
          )}

          <Card>
            <CardHeader title="What happened" />
            <CardBody className="space-y-3 text-xs leading-relaxed text-slate-400">
              <p>
                <span className="font-semibold text-slate-200">Extreme.</span> The HARSI oscillator entered the{' '}
                {signal.extremeZone === 'POSITIVE' ? 'upper' : 'lower'} band. A{' '}
                {signal.direction === 'SHORT' ? 'short' : 'long'} setup was armed — no entry yet.
              </p>
              <p>
                <span className="font-semibold text-slate-200">Reversal.</span> The HARSI candle flipped{' '}
                {signal.direction === 'SHORT' ? 'green' : 'red'}. The engine now waits for CT Volume alignment.
              </p>
              <p>
                <span className="font-semibold text-slate-200">Confirmation.</span> CT Colour matched the direction and
                price closed {signal.direction === 'SHORT' ? 'below' : 'above'} the EMA, so the entry was taken at the
                candle close.
              </p>
              <p>
                <span className="font-semibold text-slate-200">Exit.</span>{' '}
                {signal.exitSensitivity === 'extreme'
                  ? 'With extreme exit sensitivity, the trade closed on the first opposite-extreme touch; live prices are also checked intrabar.'
                  : 'After the opposite extreme and a reverted-colour exit candle, the trade closed at the confirmation close.'}
              </p>
            </CardBody>
          </Card>
        </div>
      </div>
    </>
  )
}
