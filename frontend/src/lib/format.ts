import type { Direction, SignalStatus } from './types'

export function fmtNumber(value: number | null | undefined, digits = 2): string {
  if (value === null || value === undefined || Number.isNaN(value)) return '—'
  return value.toLocaleString(undefined, {
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
  })
}

export function fmtPrice(value: number | null | undefined): string {
  if (value === null || value === undefined || Number.isNaN(value)) return '—'
  const abs = Math.abs(value)
  const digits = abs >= 1000 ? 2 : abs >= 10 ? 3 : abs >= 1 ? 4 : 6
  return value.toLocaleString(undefined, {
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
  })
}

export function fmtCompact(value: number | null | undefined): string {
  if (value === null || value === undefined || Number.isNaN(value)) return '—'
  return Intl.NumberFormat(undefined, { notation: 'compact', maximumFractionDigits: 2 }).format(value)
}

export function fmtPct(value: number | null | undefined, digits = 2): string {
  if (value === null || value === undefined || Number.isNaN(value)) return '—'
  return `${value >= 0 ? '+' : ''}${value.toFixed(digits)}%`
}

export function fmtSigned(value: number | null | undefined, digits = 2): string {
  if (value === null || value === undefined || Number.isNaN(value)) return '—'
  return `${value >= 0 ? '+' : ''}${fmtNumber(value, digits)}`
}

export type TimeDisplayMode = 'local' | 'utc'

// Display-only preference. Timestamps are always stored and transferred as
// UTC; this never affects calculations or persisted data.
let timeDisplayMode: TimeDisplayMode = 'local'

export function setTimeDisplayMode(mode: TimeDisplayMode) {
  timeDisplayMode = mode
}

export function getTimeDisplayMode(): TimeDisplayMode {
  return timeDisplayMode
}

function zoneOptions(): { timeZone?: string; timeZoneName: 'short' } {
  return timeDisplayMode === 'utc'
    ? { timeZone: 'UTC', timeZoneName: 'short' }
    : { timeZoneName: 'short' }
}

export function fmtDateTime(value: string | null | undefined): string {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '—'
  return date.toLocaleString(undefined, {
    year: 'numeric',
    month: 'short',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    ...zoneOptions(),
  })
}

export function fmtTime(value: string | null | undefined): string {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '—'
  return date.toLocaleTimeString(undefined, {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    ...zoneOptions(),
  })
}

export function timeAgo(value: string | null | undefined): string {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '—'
  const seconds = Math.round((Date.now() - date.getTime()) / 1000)
  if (seconds < 5) return 'just now'
  if (seconds < 60) return `${seconds}s ago`
  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) return `${minutes}m ago`
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return `${hours}h ago`
  const days = Math.floor(hours / 24)
  return `${days}d ago`
}

export function titleCase(value: string | null | undefined): string {
  if (!value) return '—'
  return value
    .toLowerCase()
    .split('_')
    .map((part) => part.charAt(0).toUpperCase() + part.slice(1))
    .join(' ')
}

export type Tone = 'neutral' | 'bull' | 'bear' | 'warn' | 'info' | 'accent'

export function directionTone(direction: Direction | null | undefined): Tone {
  if (direction === 'LONG') return 'bull'
  if (direction === 'SHORT') return 'bear'
  return 'neutral'
}

export function statusTone(status: SignalStatus | string): Tone {
  switch (status) {
    case 'ACTIVE':
    case 'CONFIRMED':
      return 'accent'
    case 'COMPLETED':
      return 'info'
    case 'INVALIDATED':
      return 'bear'
    case 'EXTREME_DETECTED':
    case 'WAITING_REVERSAL':
    case 'WAITING_CONFIRMATION':
      return 'warn'
    default:
      return 'neutral'
  }
}

export function pnlTone(value: number | null | undefined): Tone {
  if (value === null || value === undefined || Number.isNaN(value) || value === 0) return 'neutral'
  return value > 0 ? 'bull' : 'bear'
}

export function clamp(value: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, value))
}

export function toDateTimeInput(date: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(
    date.getMinutes(),
  )}`
}

export function browserTimezone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
  } catch {
    return 'UTC'
  }
}
