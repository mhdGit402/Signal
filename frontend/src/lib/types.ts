export type Timeframe = '1m' | '5m' | '15m'
export type Direction = 'LONG' | 'SHORT'
export type Sensitivity = 'regular' | 'high'

export type SignalStatus =
  | 'EXTREME_DETECTED'
  | 'WAITING_REVERSAL'
  | 'WAITING_CONFIRMATION'
  | 'CONFIRMED'
  | 'ACTIVE'
  | 'COMPLETED'
  | 'INVALIDATED'

export type SignalState =
  | 'IDLE'
  | 'EXTREME_DETECTED'
  | 'REVERSAL_DETECTED'
  | 'WAITING_ENTRY_CONFIRMATION'
  | 'ENTRY_CONFIRMED'
  | 'WAITING_EXIT_EXTREME'
  | 'EXIT_REVERSAL_DETECTED'
  | 'COMPLETED'
  | 'INVALIDATED'

export interface Candle {
  exchange: string
  symbol: string
  timeframe: Timeframe
  openTime: string
  closeTime: string
  open: number
  high: number
  low: number
  close: number
  volume: number
  closed: boolean
}

export interface SignalEvent {
  id?: number
  signalId: string
  eventType: string
  fromState?: string
  toState?: string
  candleTime: string
  price?: number
  oscillatorValue?: number
  message?: string
  payload?: Record<string, unknown>
  createdAt?: string
}

export interface Signal {
  id: string
  exchange: string
  symbol: string
  timeframe: Timeframe
  sensitivity: string
  direction: Direction
  status: SignalStatus
  state: SignalState
  extremeZone: 'POSITIVE' | 'NEGATIVE'
  extremeValue: number
  extremeTime: string
  extremeCandle?: Candle
  reversalTime?: string
  reversalValue?: number
  reversalCandle?: Candle
  entryTime?: string
  entryPrice?: number
  entryCandle?: Candle
  exitExtremeTime?: string
  exitExtremeValue?: number
  exitReversalTime?: string
  exitTime?: string
  exitPrice?: number
  exitCandle?: Candle
  invalidationReason?: string
  lastPrice?: number
  unrealizedPnl: number
  realizedPnl?: number
  pnlPct?: number
  quantity?: number
  margin?: number
  leverage: number
  fees?: number
  capital: number
  rsiLength: number
  openSmoothing: number
  ctMaLength: number
  upperBand: number
  upperExtreme: number
  lowerBand: number
  lowerExtreme: number
  configSnapshot?: Record<string, unknown>
  configHash?: string
  events?: SignalEvent[]
  createdAt: string
  updatedAt: string
}

export interface LiveConfig {
  exchange: string
  symbol: string
  timeframes: Timeframe[]
  sensitivity: Sensitivity
  rsiLength: number
  openSmoothing: number
  ctMaLength: number
  ctMaType: 'SMA' | 'EMA'
  dataMode: string
  upperBand: number
  upperExtreme: number
  lowerBand: number
  lowerExtreme: number
  capital: number
  leverage: number
  feeRate: number
  updatedAt?: string
}

export interface IndicatorSnapshot {
  ready: boolean
  harsiOpen: number
  harsiClose: number
  harsiRsi: number
  harsiRawRsi: number
  harsiColor: 'green' | 'red'
  oscillator: number
  extremeZone: '' | 'POSITIVE' | 'NEGATIVE'
  ctVolume: number
  ctVolumeMa: number
  ctMaReady: boolean
  ctColor: 'green' | 'red'
  priceEma: number
  priceEmaReady: boolean
  pricePosition: 'ABOVE' | 'BELOW' | 'EQUAL'
  volumeAboveMa: boolean
}

export interface ExitPending {
  since: string
  price: number
  candleColor: 'green' | 'red'
  expectedColor: 'green' | 'red'
  message: string
}

export interface LiveSnapshot {
  exchange: string
  symbol: string
  timeframe: Timeframe
  price: number
  change24hPct: number
  high24h: number
  low24h: number
  volume24h: number
  marketTime: string
  lastClosedCandle?: Candle
  openCandle?: Candle
  indicators: IndicatorSnapshot
  state: SignalState
  direction?: Direction
  current?: Signal
  active?: Signal
  recentSignals: Signal[]
  exitPending?: ExitPending
  error?: string
  updatedAt: string
}

export interface Exchange {
  id?: string
  code: string
  name: string
  enabled: boolean
  metadata?: Record<string, unknown>
  createdAt?: string
  updatedAt?: string
}

export interface Market {
  symbol: string
  baseAsset: string
  quoteAsset: string
  enabled: boolean
  exchanges: string[]
}

export interface LiveStatus {
  configLoaded: boolean
  config: LiveConfig
  streams: Array<{
    exchange: string
    symbol: string
    timeframe: Timeframe
    price: number
    state: SignalState
    updatedAt: string
    hasError: boolean
    error?: string
    direction?: Direction
  }>
  count: number
  serverTime: string
}

export interface Health {
  status: string
  version: string
  database: string
  time: string
  liveStreams: number
  liveConfigLoaded: boolean
}

export interface BacktestConfig {
  initialCapital: number
  symbol: string
  exchange: string
  sensitivity: Sensitivity
  timeframe: Timeframe
  startTime?: string
  endTime?: string
  timezone: string
  leverage: number
  feeRate: number
  ctMaLength: number
  rsiLength: number
  openSmoothing: number
}

export interface BacktestSummary {
  initialCapital: number
  finalCapital: number
  totalPnl: number
  totalReturnPct: number
  totalTrades: number
  wins: number
  losses: number
  breakeven: number
  winRate: number
  grossProfit: number
  grossLoss: number
  totalFees: number
  maxDrawdownPct: number
}

export interface Backtest {
  id: string
  status: 'pending' | 'running' | 'completed' | 'failed'
  progress: number
  exchange: string
  symbol: string
  timeframe: Timeframe
  sensitivity: Sensitivity
  startTime: string
  endTime: string
  timezone: string
  initialCapital: number
  leverage: number
  feeRate: number
  rsiLength: number
  openSmoothing: number
  ctMaLength: number
  configSnapshot?: Record<string, unknown>
  summary?: BacktestSummary
  error?: string
  candlesProcessed: number
  createdAt: string
  startedAt?: string
  completedAt?: string
}

export interface BacktestTrade {
  id: number
  backtestId: string
  seq: number
  direction: Direction
  entryPrice: number
  exitPrice: number
  entryTime: string
  exitTime: string
  entryCandle?: Candle
  exitCandle?: Candle
  quantity: number
  margin: number
  notional: number
  leverage: number
  fees: number
  grossPnl: number
  netPnl: number
  pnlPct: number
  initialCapital: number
  finalCapital: number
  exitReason: string
  createdAt: string
}

export interface WsEnvelope<T = unknown> {
  type: 'snapshot' | 'signal' | 'exit_pending' | 'error'
  exchange?: string
  symbol?: string
  timeframe?: Timeframe
  data?: T
  timestamp: string
}

export interface ApiEnvelope<T> {
  data: T
}

export interface Paginated<T> {
  data: T[]
  total: number
  limit: number
  offset: number
}
