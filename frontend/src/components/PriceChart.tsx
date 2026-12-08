import { useEffect, useMemo, useState } from 'react'
import {
  Area,
  Bar,
  CartesianGrid,
  ComposedChart,
  Line,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { api } from '@/lib/api'
import { cn } from '@/lib/cn'
import { fmtCompact, fmtDateTime, fmtPrice, fmtPct } from '@/lib/format'
import type { Candle, Timeframe } from '@/lib/types'
import { Card, CardHeader, Spinner } from './ui'

interface ChartPoint {
  time: number
  close: number
  volume: number
  ema: number | null
}

function computeEMA(values: number[], length: number): Array<number | null> {
  const out: Array<number | null> = new Array(values.length).fill(null)
  if (length < 1 || values.length < length) return out
  let sum = 0
  for (let i = 0; i < length; i += 1) sum += values[i]
  let previous = sum / length
  out[length - 1] = previous
  const alpha = 2 / (length + 1)
  for (let i = length; i < values.length; i += 1) {
    previous = alpha * values[i] + (1 - alpha) * previous
    out[i] = previous
  }
  return out
}

export function PriceChart({
  exchange,
  symbol,
  timeframe,
  emaLength,
}: {
  exchange: string
  symbol: string
  timeframe: Timeframe
  emaLength?: number
}) {
  const [candles, setCandles] = useState<Candle[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  useEffect(() => {
    let active = true
    setLoading(true)
    setError('')
    api
      .candles({ exchange, symbol, timeframe, limit: 240 })
      .then((response) => {
        if (!active) return
        const sorted = [...response.data].sort(
          (a, b) => new Date(a.openTime).getTime() - new Date(b.openTime).getTime(),
        )
        setCandles(sorted)
      })
      .catch((err: unknown) => {
        if (!active) return
        setError(err instanceof Error ? err.message : 'Failed to load candles')
      })
      .finally(() => {
        if (active) setLoading(false)
      })
    return () => {
      active = false
    }
  }, [exchange, symbol, timeframe])

  const data = useMemo<ChartPoint[]>(() => {
    const closes = candles.map((candle) => candle.close)
    const ema = computeEMA(closes, emaLength ?? 30)
    return candles.map((candle, index) => ({
      time: new Date(candle.openTime).getTime(),
      close: candle.close,
      volume: candle.volume,
      ema: ema[index],
    }))
  }, [candles, emaLength])

  const first = data[0]?.close
  const last = data[data.length - 1]?.close
  const change = first && last ? ((last - first) / first) * 100 : 0
  const up = change >= 0

  return (
    <Card>
      <CardHeader
        title="Price action"
        subtitle={`${exchange.toUpperCase()} · ${symbol} · ${timeframe} · last ${candles.length} candles`}
        action={
          <div className="text-right">
            <div className="font-mono text-lg font-semibold tabular-nums text-slate-100">{fmtPrice(last)}</div>
            <div className={cn('font-mono text-xs tabular-nums', up ? 'text-bull' : 'text-bear')}>{fmtPct(change)}</div>
          </div>
        }
      />
      <div className="h-[300px] p-3">
        {loading ? (
          <div className="flex h-full items-center justify-center gap-2 text-sm text-slate-500">
            <Spinner /> Loading candles…
          </div>
        ) : error ? (
          <div className="flex h-full items-center justify-center px-6 text-center text-sm text-bear">{error}</div>
        ) : data.length === 0 ? (
          <div className="flex h-full items-center justify-center text-sm text-slate-500">No candles returned.</div>
        ) : (
          <ResponsiveContainer width="100%" height="100%">
            <ComposedChart data={data} margin={{ top: 8, right: 8, bottom: 0, left: 0 }}>
              <defs>
                <linearGradient id="priceFill" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0%" stopColor="#14cf98" stopOpacity={0.35} />
                  <stop offset="100%" stopColor="#14cf98" stopOpacity={0.02} />
                </linearGradient>
              </defs>
              <CartesianGrid stroke="rgba(255,255,255,0.045)" vertical={false} />
              <XAxis
                dataKey="time"
                type="number"
                domain={['dataMin', 'dataMax']}
                tickFormatter={(value: number) =>
                  new Date(value).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })
                }
                tick={{ fill: '#64748b', fontSize: 10 }}
                axisLine={false}
                tickLine={false}
                minTickGap={40}
              />
              <YAxis
                yAxisId="price"
                orientation="right"
                domain={['auto', 'auto']}
                tickFormatter={(value: number) => fmtPrice(value)}
                tick={{ fill: '#64748b', fontSize: 10 }}
                axisLine={false}
                tickLine={false}
                width={70}
              />
              <YAxis yAxisId="volume" hide domain={[0, 'dataMax']} />
              <Tooltip
                contentStyle={{
                  background: '#0b1220',
                  border: '1px solid rgba(255,255,255,0.08)',
                  borderRadius: 12,
                  fontSize: 12,
                }}
                labelStyle={{ color: '#94a3b8' }}
                labelFormatter={(value) => fmtDateTime(new Date(Number(value)).toISOString())}
                formatter={(value, name) => {
                  if (name === 'volume') return [fmtCompact(Number(value)), 'Volume']
                  if (name === 'ema') return [fmtPrice(Number(value)), `EMA`]
                  return [fmtPrice(Number(value)), 'Close']
                }}
              />
              <Bar yAxisId="volume" dataKey="volume" fill="rgba(91,156,245,0.18)" radius={[2, 2, 0, 0]} />
              <Area
                yAxisId="price"
                type="monotone"
                dataKey="close"
                stroke="#14cf98"
                strokeWidth={1.6}
                fill="url(#priceFill)"
                dot={false}
                isAnimationActive={false}
              />
              <Line
                yAxisId="price"
                type="monotone"
                dataKey="ema"
                stroke="#f0b429"
                strokeWidth={1.2}
                strokeDasharray="4 4"
                dot={false}
                connectNulls
                isAnimationActive={false}
              />
            </ComposedChart>
          </ResponsiveContainer>
        )}
      </div>
    </Card>
  )
}
