import {
  Area,
  CartesianGrid,
  ComposedChart,
  ReferenceLine,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { fmtNumber, fmtSigned } from '@/lib/format'
import type { BacktestTrade } from '@/lib/types'
import { Card, CardHeader } from './ui'

interface EquityPoint {
  seq: number
  capital: number
  pnl: number
  label: string
}

export function EquityChart({
  trades,
  initialCapital,
}: {
  trades: BacktestTrade[]
  initialCapital: number
}) {
  const points: EquityPoint[] = [
    { seq: 0, capital: initialCapital, pnl: 0, label: 'Start' },
    ...trades
      .slice()
      .sort((a, b) => a.seq - b.seq)
      .map((trade) => ({
        seq: trade.seq,
        capital: trade.finalCapital,
        pnl: trade.netPnl,
        label: `Trade #${trade.seq}`,
      })),
  ]
  const last = points[points.length - 1]
  const positive = last.capital >= initialCapital

  return (
    <Card>
      <CardHeader
        title="Equity curve"
        subtitle="Compounded capital after fees, per closed trade"
        action={
          <div className="text-right">
            <div className="font-mono text-lg font-semibold tabular-nums text-slate-100">
              {fmtNumber(last.capital, 2)}
            </div>
            <div className={positive ? 'font-mono text-xs text-bull' : 'font-mono text-xs text-bear'}>
              {fmtSigned(last.capital - initialCapital, 2)}
            </div>
          </div>
        }
      />
      <div className="h-[300px] p-3">
        {points.length <= 1 ? (
          <div className="flex h-full items-center justify-center text-sm text-slate-500">
            No closed trades in this run.
          </div>
        ) : (
          <ResponsiveContainer width="100%" height="100%">
            <ComposedChart data={points} margin={{ top: 10, right: 12, bottom: 0, left: 0 }}>
              <defs>
                <linearGradient id="equityFill" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stopColor={positive ? '#14cf98' : '#f2545b'} stopOpacity={0.35} />
                  <stop offset="100%" stopColor={positive ? '#14cf98' : '#f2545b'} stopOpacity={0.02} />
                </linearGradient>
              </defs>
              <CartesianGrid stroke="rgba(255,255,255,0.045)" vertical={false} />
              <XAxis
                dataKey="seq"
                tickFormatter={(value: number) => (value === 0 ? 'Start' : `#${value}`)}
                tick={{ fill: '#64748b', fontSize: 10 }}
                axisLine={false}
                tickLine={false}
                minTickGap={24}
              />
              <YAxis
                domain={['auto', 'auto']}
                tickFormatter={(value: number) => fmtNumber(value, 0)}
                tick={{ fill: '#64748b', fontSize: 10 }}
                axisLine={false}
                tickLine={false}
                width={64}
              />
              <Tooltip
                contentStyle={{
                  background: '#0b1220',
                  border: '1px solid rgba(255,255,255,0.08)',
                  borderRadius: 12,
                  fontSize: 12,
                }}
                labelStyle={{ color: '#94a3b8' }}
                labelFormatter={(value) => (Number(value) === 0 ? 'Start' : `Trade #${value}`)}
                formatter={(value, name) =>
                  name === 'capital'
                    ? [fmtNumber(Number(value), 2), 'Capital']
                    : [fmtSigned(Number(value), 2), 'Trade PnL']
                }
              />
              <ReferenceLine
                y={initialCapital}
                stroke="rgba(148,163,184,0.4)"
                strokeDasharray="4 4"
                label={{ value: 'initial', position: 'insideBottomLeft', fill: '#64748b', fontSize: 10 }}
              />
              <Area
                type="monotone"
                dataKey="capital"
                stroke={positive ? '#14cf98' : '#f2545b'}
                strokeWidth={1.8}
                fill="url(#equityFill)"
                dot={false}
                isAnimationActive={false}
              />
            </ComposedChart>
          </ResponsiveContainer>
        )}
      </div>
    </Card>
  )
}
