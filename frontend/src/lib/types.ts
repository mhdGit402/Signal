export type Timeframe = '1m' | '5m' | '15m'
export type Direction = 'LONG' | 'SHORT'
export type EntrySensitivity = 'regular' | 'high'
/** @deprecated use EntrySensitivity */
export type Sensitivity = EntrySensitivity
export type ExitSensitivity = 'regular' | 'extreme'
export type CapitalMode = 'compound' | 'independent'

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

/**
 * SetupState is the detection lifecycle. It is separate from a signal's state:
 * a setup can be forming while another trade is open, and it produces at most
 * one signal.
 */
export type SetupState =
  | 'WAITING_FOR_EXTREME'
  | 'EXTREME_REACHED'
  | 'WAITING_FOR_COLOR_REVERSAL'
  | 'COLOR_REVERSAL_CONFIRMED'
  | 'WAITING_FOR_EMA_CONFIRMATION'
  | 'ENTRY_CONFIRMED'
  | 'INVALIDATED'
  | 'EXPIRED'

/** Setup is a detection in progress, tracked independently of the active trade. */
export interface Setup {
  id: string
  exchange: string
  symbol: string
  timeframe: Timeframe
  direction: Direction
  state: SetupState
  entrySensitivity: EntrySensitivity
  exitSensitivity: ExitSensitivity
  createdAt: string
  updatedAt: string
  extremeTime?: string
  extremeZone?: 'POSITIVE' | 'NEGATIVE'
  extremeValue?: number
  reversalTime?: string
  reversalColor?: string
  reversalValue?: number
  emaTime?: string
  emaPrice?: number
  emaValue?: number
  calculationMode?: CalculationMode
  signalId?: string
  invalidationReason?: string
  sourceEventTime?: string
  sessionId?: string
}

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
  entrySensitivity: EntrySensitivity
  exitSensitivity: ExitSensitivity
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
  exitReason?: string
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
  /** Application session that generated this signal (absent on legacy rows). */
  sessionId?: string
  /** `forward` = generated after the signal-generation boundary; `legacy` = recorded before it. */
  generationMode?: GenerationMode
  /** UTC moment the signal was emitted. */
  generatedAt?: string
  /** Market event (candle close or live price) that triggered it. */
  sourceEventTime?: string
  events?: SignalEvent[]
  createdAt: string
  updatedAt: string
}

export interface LiveConfig {
  exchange: string
  symbol: string
  timeframes: Timeframe[]
  entrySensitivity: EntrySensitivity
  exitSensitivity: ExitSensitivity
  rsiLength: number
  openSmoothing: number
  ctMaLength: number
  ctMaType: 'SMA' | 'EMA'
  dataMode: CalculationMode
  upperBand: number
  upperExtreme: number
  lowerBand: number
  lowerExtreme: number
  capital: number
  leverage: number
  feeRate: number
  updatedAt?: string
}

export type CalculationMode = 'candle_close' | 'realtime'
export type CandleColor = 'green' | 'red' | 'neutral'

export interface PriceComparison {
  price: number
  ema: number
  emaReady: boolean
  result: 'ABOVE' | 'BELOW' | 'EQUAL'
  delta: number
  deltaPct: number
  symbol: string
  timeframe: string
  mode: CalculationMode
  priceTime: string
  version: string
}

export interface ProvisionalState {
  candle: {
    exchange: string
    symbol: string
    timeframe: string
    openTime: string
    closeTime: string
    open: number
    high: number
    low: number
    close: number
    volume: number
    closed: boolean
  }
  mode: CalculationMode
  calculatedAt: string
  version: string
  price: number
}

export interface IndicatorSnapshot {
  ready: boolean
  harsiOpen: number
  harsiClose: number
  harsiRsi: number
  harsiRawRsi: number
  harsiColor: CandleColor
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

/** Authoritative latest market price for one exchange+symbol. */
export interface MarketPriceSnapshot {
  exchange: string
  symbol: string
  price: number
  change24hPct: number
  high24h: number
  low24h: number
  volume24h: number
  marketTime: string
  source: 'websocket' | 'websocket-kline' | 'rest' | 'restored' | string
  sequence: number
  connected: boolean
  connectionStatus: string
  lastEventAt: string
  updateId: string
  updatedAt: string
}

export interface LiveSnapshot {
  exchange: string
  symbol: string
  timeframe: Timeframe
  /** Latest market price (continuous, intrabar) shared by every panel. */
  price: number
  change24hPct: number
  high24h: number
  low24h: number
  volume24h: number
  marketTime: string
  market?: MarketPriceSnapshot
  marketStale?: boolean
  updateId?: string
  /** Confirmed, closed candle used by strategy and indicator rules. */
  lastClosedCandle?: Candle
  openCandle?: Candle
  /** Mode that produced `indicators`. */
  calculationMode: CalculationMode
  /** True when `indicators` were calculated from the still-forming candle. */
  provisional: boolean
  /** When the published indicator values were computed. */
  calculatedAt: string
  /** Authoritative price-versus-EMA comparison shared with the strategy. */
  comparison?: PriceComparison
  /** The forming candle used for the provisional calculation. */
  provisionalState?: ProvisionalState
  indicators: IndicatorSnapshot
  state: SignalState
  direction?: Direction
  current?: Signal
  active?: Signal
  recentSignals: Signal[]
  /** Detections in progress, shown separately from the active trade. */
  developingSetups?: Setup[]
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

export type GenerationMode = 'forward' | 'legacy'

/** History scope: `forward` is the default and never includes legacy rows. */
export type SignalScope = 'forward' | 'all' | 'legacy' | 'session'

export interface StreamPhase {
  exchange: string
  symbol: string
  timeframe: Timeframe
  phase: 'connecting' | 'synchronizing' | 'initializing' | 'ready' | 'failed'
  ready: boolean
  sessionId: string
  readyAt?: string
  signalStartAt?: string
  firstEligibleCandleOpen?: string
  lastProcessedCandleOpen?: string
  warmupCandles: number
  recoveredSignalId?: string
  awaitingFirstCandle: boolean
  error?: string
  updatedAt?: string
}

export interface EngineSession {
  sessionId: string
  startedAt: string
  readyAt?: string
  signalStartAt?: string
  status: 'initializing' | 'syncing' | 'ready' | 'degraded' | 'stopped'
  mode: GenerationMode
  boundarySkew?: string
  warmupCandles: number
  recovered: boolean
  count: number
  readyCount: number
  serverTime: string
  streams: StreamPhase[]
}

export interface SignalHistoryInfo {
  scope: SignalScope
  defaultScope: SignalScope
  generationMode: GenerationMode
  forwardSignals: number
  legacySignals: number
  totalSignals: number
  session: EngineSession
  recentSessions: Array<Record<string, unknown>>
  serverTime: string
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
    marketStale?: boolean
    updateId?: string
    marketTime?: string
    connectionStatus?: string
    source?: string
    /** Forward-only boundary state for this stream, when the engine reports it. */
    forwardOnly?: StreamPhase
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
  entrySensitivity: EntrySensitivity
  exitSensitivity: ExitSensitivity
  capitalMode: CapitalMode
  timeframe: Timeframe
  startTime?: string
  endTime?: string
  timezone: string
  leverage: number
  feeRate: number
  ctMaLength: number
  rsiLength: number
  openSmoothing: number
  /** Calculation mode for the run; real-time runs are reported as approximate. */
  dataMode?: CalculationMode
}

export interface BacktestSummary {
  /** Mode that produced the run. */
  calculationMode?: CalculationMode
  /** `exact` when the mode could be reproduced from the available data. */
  fidelity?: 'exact' | 'approximate'
  fidelityNote?: string
  initialCapital: number
  finalCapital: number
  capitalMode?: CapitalMode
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
  averagePnl?: number
  averageWin?: number
  averageLoss?: number
  liquidatedTrades?: number
  terminatedEarly?: boolean
}

export interface Backtest {
  id: string
  status: 'pending' | 'running' | 'completed' | 'failed'
  progress: number
  exchange: string
  symbol: string
  timeframe: Timeframe
  entrySensitivity: EntrySensitivity
  exitSensitivity: ExitSensitivity
  capitalMode: CapitalMode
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
  exitSensitivity?: ExitSensitivity
  liquidated?: boolean
  createdAt: string
}

export interface RefreshStreamResult {
  exchange: string
  symbol: string
  timeframe: Timeframe
  price: number
  updateId: string
  marketTime: string
  error?: string
}

export interface RefreshReport {
  updateId: string
  startedAt: string
  completedAt: string
  durationMs: number
  streams: RefreshStreamResult[]
  errors: string[]
  snapshotCount: number
}

export interface RefreshResult {
  report: RefreshReport
  snapshots: LiveSnapshot[]
  markets: MarketPriceSnapshot[]
  serverTime: string
}

export interface SignalSummary {
  totalSignals: number
  confirmedEntries: number
  completed: number
  open: number
  wins: number
  losses: number
  breakeven: number
  winRate: number
  totalRealizedPnl: number
  averageRealizedPnl: number
  averageWin: number
  averageLoss: number
  averageDurationSec: number
  longSignals: number
  shortSignals: number
  liquidated: number
  totalFees: number
}

export type WsEnvelope<T = unknown> = {
  type: 'snapshot' | 'signal' | 'exit_pending' | 'error' | 'refresh'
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
