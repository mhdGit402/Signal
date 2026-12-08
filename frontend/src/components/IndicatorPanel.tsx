import { cn } from '@/lib/cn'
import { fmtCompact, fmtNumber, fmtPrice } from '@/lib/format'
import type { CandleColor, IndicatorSnapshot, LiveConfig, PriceComparison } from '@/lib/types'
import { Badge, Card, CardHeader } from './ui'

function zoneLabel(zone: string, sensitivity?: string) {
  if (zone === 'POSITIVE') return sensitivity === 'high' ? 'Upper extreme (> +30)' : 'Upper band (+20…+30)'
  if (zone === 'NEGATIVE') return sensitivity === 'high' ? 'Lower extreme (< −30)' : 'Lower band (−30…−20)'
  return 'Neutral'
}
function candleTone(color: CandleColor) {
  if (color === 'green') return { text: 'text-bull', fill: 'fill-bull/70', label: 'green' }
  if (color === 'red') return { text: 'text-bear', fill: 'fill-bear/70', label: 'red' }
  return { text: 'text-slate-300', fill: 'fill-slate-400/60', label: 'neutral' }
}

export function IndicatorPanel({
  indicators,
  config,
  comparison,
  calculationMode,
  provisional,
  calculatedAt,
}: {
  indicators?: IndicatorSnapshot
  config?: LiveConfig
  comparison?: PriceComparison
  calculationMode?: string
  provisional?: boolean
  calculatedAt?: string
}) {
  if (!indicators) {
    return (
      <Card>
        <CardHeader title="Indicator state" subtitle="HARSI oscillator · CT Volume" />
        <div className="p-5 text-sm text-slate-500">Waiting for the first closed candle…</div>
      </Card>
    )
  }

  const oscillator = indicators.oscillator ?? indicators.harsiClose
  const clamped = Math.max(-50, Math.min(50, oscillator))
  const needle = ((clamped + 50) / 100) * 100
  const maxVolume = Math.max(indicators.ctVolume, indicators.ctVolumeMa, 1)
  const volumePct = (indicators.ctVolume / maxVolume) * 100
  const maPct = (indicators.ctVolumeMa / maxVolume) * 100
  const upperBand = config?.upperBand ?? 20
  const upperExtreme = config?.upperExtreme ?? 30
  const lowerBand = config?.lowerBand ?? -20
  const lowerExtreme = config?.lowerExtreme ?? -30
  const band = (value: number) => ((value + 50) / 100) * 100

  const tone = candleTone(indicators.harsiColor)
  const candleColor = tone.text
  const bodyTop = Math.min(indicators.harsiOpen, indicators.harsiClose)
  const bodyHeight = Math.max(Math.abs(indicators.harsiClose - indicators.harsiOpen), 0.8)
  const scaleMin = Math.min(indicators.harsiOpen, indicators.harsiClose, bodyTop) - 6
  const scaleMax = Math.max(indicators.harsiOpen, indicators.harsiClose, bodyTop + bodyHeight) + 6
  const range = Math.max(scaleMax - scaleMin, 1)
  const toY = (value: number) => 80 - ((value - scaleMin) / range) * 70

  return (
    <Card>
      <CardHeader
        title="Indicator state"
        subtitle={`HARSI zero-median oscillator · CT Volume candle · ${
          provisional ? 'real-time, forming candle' : 'candle close'
        }${calculationMode ? '' : ''}`}
        action={
          <Badge tone={indicators.extremeZone === 'POSITIVE' ? 'bear' : indicators.extremeZone === 'NEGATIVE' ? 'bull' : 'neutral'} dot>
            {zoneLabel(indicators.extremeZone, config?.entrySensitivity)}
          </Badge>
        }
      />
      <div className="space-y-6 p-5">
        <div>
          <div className="mb-2 flex items-end justify-between">
            <div>
              <div className="text-[11px] font-semibold uppercase tracking-[0.09em] text-slate-500">HARSI oscillator</div>
              <div className={cn('font-mono text-2xl font-semibold tabular-nums', candleColor)}>
                {fmtNumber(oscillator, 2)}
              </div>
            </div>
            <div className="text-right text-[11px] text-slate-500">
              raw RSI <span className="font-mono text-slate-300">{fmtNumber(indicators.harsiRawRsi, 1)}</span>
            </div>
          </div>
          <div className="relative mt-3 h-3 rounded-full bg-gradient-to-r from-bull/25 via-white/[0.04] to-bear/25">
            <div
              className="absolute inset-y-0 rounded-sm border-x border-bull/40 bg-bull/10"
              style={{ left: `${band(lowerExtreme)}%`, width: `${band(lowerBand) - band(lowerExtreme)}%` }}
            />
            <div
              className="absolute inset-y-0 rounded-sm border-x border-bear/40 bg-bear/10"
              style={{ left: `${band(upperBand)}%`, width: `${band(upperExtreme) - band(upperBand)}%` }}
            />
            <div className="absolute -top-1 h-5 w-1 -translate-x-1/2 rounded-full bg-white shadow-[0_0_12px_rgba(255,255,255,0.6)]" style={{ left: `${needle}%` }} />
          </div>
          <div className="mt-1.5 flex justify-between font-mono text-[10px] text-slate-600">
            <span>−50</span>
            <span>{lowerExtreme}</span>
            <span>{lowerBand}</span>
            <span>0</span>
            <span>+{upperBand}</span>
            <span>+{upperExtreme}</span>
            <span>+50</span>
          </div>
        </div>

        <div className="grid grid-cols-[auto_1fr] items-center gap-5">
          <div className="flex flex-col items-center gap-1">
            <svg viewBox="0 0 48 88" className="h-20 w-12">
              <line x1="24" x2="24" y1={toY(Math.max(indicators.harsiOpen, indicators.harsiClose))} y2={toY(Math.min(indicators.harsiOpen, indicators.harsiClose))} stroke="currentColor" className={candleColor} strokeWidth="1.5" />
              <rect
                x="14"
                y={toY(bodyTop + bodyHeight)}
                width="20"
                height={Math.max(2, (bodyHeight / range) * 70)}
                rx="2"
                className={cn(tone.fill)}
              />
            </svg>
            <span className={cn('text-[10px] font-semibold uppercase tracking-wide', candleColor)}>
              HARSI {tone.label}
            </span>
          </div>
          <div className="space-y-2">
            <div className="flex items-center justify-between text-sm">
              <span className="text-slate-500">HARSI open / close</span>
              <span className="font-mono tabular-nums text-slate-200">
                {fmtNumber(indicators.harsiOpen, 2)} / {fmtNumber(indicators.harsiClose, 2)}
              </span>
            </div>
            <div className="flex items-center justify-between text-sm">
              <span className="text-slate-500">CT candle</span>
              <Badge tone={indicators.ctColor === 'green' ? 'bull' : 'bear'}>{indicators.ctColor}</Badge>
            </div>
            <div className="flex items-center justify-between text-sm">
              <span className="text-slate-500">Price vs EMA({config?.ctMaLength ?? '—'})</span>
              <span className="font-mono tabular-nums text-slate-200">
                {fmtPrice(indicators.priceEma)}{' '}
                <span className={indicators.pricePosition === 'ABOVE' ? 'text-bull' : indicators.pricePosition === 'BELOW' ? 'text-bear' : 'text-slate-400'}>
                  {indicators.pricePosition.toLowerCase()}
                </span>
              </span>
            </div>
            {comparison ? (
              <div className="flex items-center justify-between text-sm">
                <span className="text-slate-500">Comparison input</span>
                <span className="font-mono tabular-nums text-slate-300">
                  {fmtPrice(comparison.price)} · Δ {comparison.deltaPct >= 0 ? '+' : ''}
                  {fmtNumber(comparison.deltaPct, 3)}%
                </span>
              </div>
            ) : null}
          </div>
        </div>

        <div>
          <div className="mb-2 flex items-center justify-between">
            <span className="text-[11px] font-semibold uppercase tracking-[0.09em] text-slate-500">
              CT volume
              {calculatedAt ? (
                <span className="ml-2 font-mono text-[10px] normal-case tracking-normal text-slate-600">
                  calc {new Date(calculatedAt).toLocaleTimeString()}
                </span>
              ) : null}
            </span>
            <span className="font-mono text-xs text-slate-400">
              {fmtCompact(indicators.ctVolume)} / MA {fmtCompact(indicators.ctVolumeMa)}
            </span>
          </div>
          <div className="relative h-2.5 overflow-hidden rounded-full bg-white/[0.05]">
            <div className="h-full rounded-full bg-info/50" style={{ width: `${volumePct}%` }} />
            <div className="absolute inset-y-0 w-px bg-warn" style={{ left: `${Math.min(100, maPct)}%` }} />
          </div>
          <div className="mt-1.5 flex justify-between text-[10px] text-slate-600">
            <span>{indicators.volumeAboveMa ? 'Volume above MA' : 'Volume below MA'}</span>
            <span className={indicators.ctMaReady ? 'text-slate-500' : 'text-warn'}>
              {indicators.ctMaReady ? 'MA ready' : 'MA warming up'}
            </span>
          </div>
        </div>
      </div>
    </Card>
  )
}
