import type {
  ApiEnvelope,
  Backtest,
  BacktestConfig,
  BacktestTrade,
  Candle,
  EngineSession,
  Exchange,
  Health,
  LiveConfig,
  LiveSnapshot,
  LiveStatus,
  Market,
  MarketPriceSnapshot,
  Paginated,
  RefreshResult,
  Signal,
  SignalHistoryInfo,
  SignalScope,
  SignalSummary,
  Timeframe,
} from './types'

const API_BASE = (import.meta.env.VITE_API_BASE as string | undefined)?.replace(/\/$/, '') || '/api/v1'

export class ApiError extends Error {
  status: number
  constructor(message: string, status: number) {
    super(message)
    this.name = 'ApiError'
    this.status = status
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(`${API_BASE}${path}`, {
    headers: {
      Accept: 'application/json',
      ...(init?.body ? { 'Content-Type': 'application/json' } : {}),
      ...(init?.headers || {}),
    },
    ...init,
  })
  if (response.status === 204) {
    return undefined as T
  }
  const text = await response.text()
  let payload: unknown = null
  if (text) {
    try {
      payload = JSON.parse(text)
    } catch {
      payload = { error: text }
    }
  }
  if (!response.ok) {
    const message =
      payload && typeof payload === 'object' && 'error' in payload
        ? String((payload as { error: unknown }).error)
        : `Request failed with status ${response.status}`
    throw new ApiError(message, response.status)
  }
  return payload as T
}

function query(params: Record<string, string | number | undefined | null>): string {
  const search = new URLSearchParams()
  Object.entries(params).forEach(([key, value]) => {
    if (value !== undefined && value !== null && `${value}` !== '') {
      search.set(key, String(value))
    }
  })
  const value = search.toString()
  return value ? `?${value}` : ''
}

export const api = {
  health: () => request<Health>('/health'),

  exchanges: () => request<ApiEnvelope<Exchange[]>>('/exchanges'),
  patchExchange: (code: string, enabled: boolean) =>
    request<{ code: string; enabled: boolean }>(`/exchanges/${encodeURIComponent(code)}`, {
      method: 'PATCH',
      body: JSON.stringify({ enabled }),
    }),
  markets: () => request<ApiEnvelope<Market[]>>('/markets'),

  candles: (params: { exchange: string; symbol: string; timeframe: Timeframe; limit?: number }) =>
    request<ApiEnvelope<Candle[]>>(`/candles${query(params)}`),

  getLiveConfig: () => request<ApiEnvelope<LiveConfig>>('/algorithm/config'),
  saveLiveConfig: (config: LiveConfig) =>
    request<ApiEnvelope<LiveConfig>>('/algorithm/config', {
      method: 'PUT',
      body: JSON.stringify(config),
    }),

  liveStatus: () => request<LiveStatus>('/live/status'),
  liveSession: () => request<ApiEnvelope<EngineSession>>('/live/session'),
  signalHistoryInfo: () => request<ApiEnvelope<SignalHistoryInfo>>('/signals/history'),
  liveSnapshots: (params?: { exchange?: string; symbol?: string; timeframe?: string }) =>
    request<ApiEnvelope<LiveSnapshot[]>>(`/live/snapshots${query(params || {})}`),
  liveMarkets: () => request<ApiEnvelope<MarketPriceSnapshot[]>>('/live/markets'),
  refreshLive: () => request<ApiEnvelope<RefreshResult>>('/live/refresh', { method: 'POST' }),

  signals: (params: {
    scope?: SignalScope
    sessionId?: string
    exchange?: string
    symbol?: string
    timeframe?: string
    entrySensitivity?: string
    exitSensitivity?: string
    direction?: string
    status?: string
    from?: string
    to?: string
    limit?: number
    offset?: number
  }) => request<Paginated<Signal>>(`/signals${query(params)}`),
  signalsSummary: (params: {
    scope?: SignalScope
    sessionId?: string
    exchange?: string
    symbol?: string
    timeframe?: string
    entrySensitivity?: string
    exitSensitivity?: string
    direction?: string
    status?: string
    from?: string
    to?: string
  }) => request<ApiEnvelope<SignalSummary>>(`/signals/summary${query(params)}`),
  activeSignals: () => request<ApiEnvelope<Signal[]>>('/signals/active'),
  signal: (id: string) => request<ApiEnvelope<Signal>>(`/signals/${encodeURIComponent(id)}`),

  getBacktestPreset: () => request<ApiEnvelope<BacktestConfig>>('/backtests/config'),
  saveBacktestPreset: (config: BacktestConfig) =>
    request<ApiEnvelope<BacktestConfig>>('/backtests/config', {
      method: 'PUT',
      body: JSON.stringify(config),
    }),
  createBacktest: (config: BacktestConfig) =>
    request<ApiEnvelope<Backtest>>('/backtests', {
      method: 'POST',
      body: JSON.stringify(config),
    }),
  backtests: (params?: { limit?: number; offset?: number }) =>
    request<Paginated<Backtest>>(`/backtests${query(params || {})}`),
  backtest: (id: string) => request<ApiEnvelope<Backtest>>(`/backtests/${encodeURIComponent(id)}`),
  backtestTrades: (id: string, params?: { limit?: number; offset?: number }) =>
    request<Paginated<BacktestTrade>>(`/backtests/${encodeURIComponent(id)}/trades${query(params || {})}`),
  deleteBacktest: (id: string) =>
    request<void>(`/backtests/${encodeURIComponent(id)}`, { method: 'DELETE' }),
}

export function signalSocketUrl(params?: { exchange?: string; symbol?: string; timeframe?: string }) {
  const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
  const base = (import.meta.env.VITE_WS_BASE as string | undefined)?.replace(/\/$/, '')
  const root = base || `${protocol}//${window.location.host}/ws/v1/signals`
  return `${root}${query(params || {})}`
}

export { API_BASE }
