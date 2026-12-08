import { cn } from '@/lib/cn'
import {
  directionTone,
  fmtDateTime,
  fmtPct,
  fmtPrice,
  fmtSigned,
  pnlTone,
  statusTone,
  timeAgo,
  titleCase,
} from '@/lib/format'
import type { Signal } from '@/lib/types'
import { Badge, EmptyState } from './ui'

function realizedPnl(signal: Signal): number | undefined {
  if (signal.realizedPnl !== undefined && signal.realizedPnl !== null) return signal.realizedPnl
  if (signal.status === 'ACTIVE') return signal.unrealizedPnl
  return undefined
}

export function SignalTable({
  signals,
  onSelect,
  emptyTitle = 'No signals yet',
  emptyDescription = 'Signals appear here as soon as the live engine detects an extreme.',
}: {
  signals: Signal[]
  onSelect?: (signal: Signal) => void
  emptyTitle?: string
  emptyDescription?: string
}) {
  if (signals.length === 0) {
    return <EmptyState title={emptyTitle} description={emptyDescription} />
  }

  return (
    <div className="overflow-x-auto">
      <table className="w-full min-w-[820px] border-collapse text-sm">
        <thead>
          <tr className="border-b border-white/[0.06] text-left text-[10px] uppercase tracking-[0.1em] text-slate-500">
            <th className="px-4 py-2.5 font-semibold">Setup</th>
            <th className="px-4 py-2.5 font-semibold">Status</th>
            <th className="px-4 py-2.5 font-semibold">Extreme</th>
            <th className="px-4 py-2.5 font-semibold">Entry</th>
            <th className="px-4 py-2.5 font-semibold">Exit</th>
            <th className="px-4 py-2.5 text-right font-semibold">PnL</th>
            <th className="px-4 py-2.5 font-semibold">Origin</th>
            <th className="px-4 py-2.5 text-right font-semibold">Updated</th>
          </tr>
        </thead>
        <tbody>
          {signals.map((signal) => {
            const pnl = realizedPnl(signal)
            return (
              <tr
                key={signal.id}
                onClick={() => onSelect?.(signal)}
                onKeyDown={(event) => {
                  if (event.key === 'Enter' || event.key === ' ') {
                    event.preventDefault()
                    onSelect?.(signal)
                  }
                }}
                tabIndex={onSelect ? 0 : undefined}
                className={cn(
                  'border-b border-white/[0.04] transition last:border-0',
                  onSelect && 'cursor-pointer hover:bg-white/[0.03] focus:bg-white/[0.03] focus:outline-none',
                )}
              >
                <td className="px-4 py-3">
                  <div className="flex items-center gap-2">
                    <Badge tone={directionTone(signal.direction)}>{signal.direction}</Badge>
                    <div className="min-w-0">
                      <div className="truncate text-xs font-medium text-slate-200">
                        {signal.symbol}
                        <span className="ml-1 text-slate-500">· {signal.timeframe}</span>
                      </div>
                      <div className="text-[10px] uppercase tracking-wide text-slate-600">
                        {signal.exchange} · E {signal.entrySensitivity} · X {signal.exitSensitivity}
                      </div>
                    </div>
                  </div>
                </td>
                <td className="px-4 py-3">
                  <Badge tone={statusTone(signal.status)} dot>
                    {titleCase(signal.status)}
                  </Badge>
                </td>
                <td className="px-4 py-3">
                  <div className="font-mono text-xs tabular-nums text-slate-300">{fmtSigned(signal.extremeValue, 2)}</div>
                  <div className="text-[10px] text-slate-600">{fmtDateTime(signal.extremeTime)}</div>
                </td>
                <td className="px-4 py-3 font-mono text-xs tabular-nums text-slate-300">
                  {signal.entryPrice !== undefined ? fmtPrice(signal.entryPrice) : '—'}
                  {signal.entryTime && <div className="text-[10px] text-slate-600">{fmtDateTime(signal.entryTime)}</div>}
                </td>
                <td className="px-4 py-3 font-mono text-xs tabular-nums text-slate-300">
                  {signal.exitPrice !== undefined ? fmtPrice(signal.exitPrice) : '—'}
                  {signal.exitTime && <div className="text-[10px] text-slate-600">{fmtDateTime(signal.exitTime)}</div>}
                </td>
                <td className="px-4 py-3 text-right">
                  {pnl === undefined ? (
                    <span className="text-slate-600">—</span>
                  ) : (
                    <>
                      <div className={cn('font-mono text-xs font-semibold tabular-nums', pnlTone(pnl) === 'bull' ? 'text-bull' : pnlTone(pnl) === 'bear' ? 'text-bear' : 'text-slate-300')}>
                        {fmtSigned(pnl, 2)}
                      </div>
                      {signal.pnlPct !== undefined && (
                        <div className="text-[10px] text-slate-500">{fmtPct(signal.pnlPct)}</div>
                      )}
                    </>
                  )}
                </td>
                <td className="px-4 py-3">
                  {signal.generationMode === 'legacy' ? (
                    <Badge tone="warn">pre-policy</Badge>
                  ) : signal.generationMode === 'forward' ? (
                    <span
                      className="font-mono text-[10px] text-slate-500"
                      title={signal.generatedAt ? `generated ${fmtDateTime(signal.generatedAt)}` : undefined}
                    >
                      forward
                      {signal.sessionId && <div className="text-slate-600">#{signal.sessionId.slice(0, 8)}</div>}
                    </span>
                  ) : (
                    <span className="text-[10px] text-slate-600">—</span>
                  )}
                </td>
                <td className="px-4 py-3 text-right text-[11px] text-slate-500" title={fmtDateTime(signal.updatedAt)}>
                  {timeAgo(signal.updatedAt)}
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}
