package live

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/signal-platform/backend/internal/algorithm"
	"github.com/signal-platform/backend/internal/config"
	"github.com/signal-platform/backend/internal/domain"
	"github.com/signal-platform/backend/internal/exchange"
	"github.com/signal-platform/backend/internal/indicators"
	"github.com/signal-platform/backend/internal/store"
	"github.com/signal-platform/backend/internal/strategy"
	"github.com/signal-platform/backend/internal/ws"
)

type persistedSignal struct {
	hash string
	id   uuid.UUID
}

type streamRuntime struct {
	mu              sync.Mutex // guards engine, indicators, candles and snapshot
	runMu           sync.Mutex // serialises full sync cycles for this stream
	lastRun         time.Time
	snapshot        Snapshot
	initialized     bool
	cfgHash         string
	exitSensitivity string
	engine          *algorithm.Engine
	inds            *strategy.IndicatorSet
	lastClosed      time.Time
	lastCandle      *domain.Candle
	openCandle      *domain.Candle
	lastSnap        strategy.Snapshot

	// Provisional state: the currently forming candle and the indicators
	// recalculated from it on every tick, always from the confirmed baseline.
	// It never feeds the confirmed indicators or the closed-candle strategy.
	provSnap       strategy.Snapshot
	provPrice      float64
	provUpdatedAt  time.Time
	provOpenTime   time.Time
	provCalculated bool

	persisted     map[string]persistedSignal
	lastStateSave time.Time
	lastEvalSave  time.Time
	lastPublish   time.Time
	pending       []domain.Candle

	// Forward-only session state. A stream becomes ready only after its
	// indicators are initialized and its signal-generation boundary is set;
	// until then no market event can produce a signal.
	ready               bool
	phase               string
	sessionID           string
	boundary            domain.SignalBoundary
	warmupCount         int
	awaitingFirstCandle bool
	recovered           bool
	recoveredSignal     string
	errText             string
	updatedAt           time.Time
	lastSnapshot        Snapshot
}

type Manager struct {
	cfg      config.Config
	store    *store.Store
	registry *exchange.Registry
	hub      *ws.Hub
	log      *slog.Logger

	mu        sync.RWMutex
	liveCfg   domain.LiveConfig
	hasConfig bool
	configAt  time.Time
	exchanges []domain.Exchange
	pairs     []domain.TradingPair
	catalogAt time.Time
	streams   map[string]*streamRuntime

	market       *MarketStore
	workers      map[string]context.CancelFunc
	marketSaveAt map[string]time.Time

	refreshMu       sync.Mutex
	refreshInFlight chan struct{}
	lastRefresh     *RefreshReport

	reloadCh chan struct{}
	sem      chan struct{}
	wg       sync.WaitGroup

	session   *sessionState
	syncTotal int
	syncDone  int
}

func New(cfg config.Config, st *store.Store, registry *exchange.Registry, hub *ws.Hub, log *slog.Logger) *Manager {
	m := &Manager{
		cfg:          cfg,
		store:        st,
		registry:     registry,
		hub:          hub,
		log:          log.With("component", "live"),
		streams:      map[string]*streamRuntime{},
		market:       NewMarketStore(cfg.MarketStaleAfter),
		workers:      map[string]context.CancelFunc{},
		marketSaveAt: map[string]time.Time{},
		reloadCh:     make(chan struct{}, 1),
		sem:          make(chan struct{}, 8),
	}
	hub.SetInitialSnapshot(m.initialSnapshots)
	return m
}

// Start runs the forward-only startup sequence and then the poll loop.
//
// Startup order is fixed:
//  1. restore persisted market prices,
//  2. load the live configuration and the exchange/pair catalog,
//  3. establish the application session id and initialization timestamp,
//  4. synchronize every configured stream: fetch warm-up candles, initialize
//     indicators, establish the signal-generation boundary and recover any
//     active trade,
//  5. open the exchange WebSockets and mark the engine ready,
//  6. evaluate new market events only, forward from the boundary.
//
// Warm-up candles are fed to indicators and never to the signal state machine,
// so a restart can never reconstruct historical signals.
func (m *Manager) Start(ctx context.Context) {
	m.Startup(ctx)

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		ticker := time.NewTicker(m.cfg.LivePollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-m.reloadCh:
				m.reloadConfig(ctx)
				m.loadCatalog(ctx)
				m.dispatch(ctx)
			case <-ticker.C:
				m.mu.RLock()
				configAge := time.Since(m.configAt)
				catalogAge := time.Since(m.catalogAt)
				m.mu.RUnlock()
				if configAge > 60*time.Second {
					m.reloadConfig(ctx)
				}
				if catalogAge > 60*time.Second {
					m.loadCatalog(ctx)
				}
				m.dispatch(ctx)
			}
		}
	}()
}

func (m *Manager) Wait() { m.wg.Wait() }

func (m *Manager) Reload() {
	select {
	case m.reloadCh <- struct{}{}:
	default:
	}
}

func (m *Manager) restoreMarket(ctx context.Context) {
	rows, err := m.store.LoadMarketPrices(ctx)
	if err != nil {
		m.log.Warn("restore market prices failed", "error", err)
		return
	}
	m.market.restore(rows)
}

func (m *Manager) reloadConfig(ctx context.Context) {
	cfg, err := m.store.GetLiveConfig(ctx)
	if err != nil {
		m.log.Warn("load live configuration failed", "error", err)
		return
	}
	if err := cfg.Validate(); err != nil {
		m.log.Warn("stored live configuration is invalid", "error", err)
		return
	}
	m.mu.Lock()
	m.liveCfg = cfg
	m.hasConfig = true
	m.configAt = time.Now()
	m.mu.Unlock()
}

func (m *Manager) loadCatalog(ctx context.Context) {
	exchanges, err := m.store.ListExchanges(ctx)
	if err != nil {
		m.log.Warn("load exchange catalog failed", "error", err)
		return
	}
	pairs, err := m.store.ListPairs(ctx)
	if err != nil {
		m.log.Warn("load pair catalog failed", "error", err)
		return
	}
	m.mu.Lock()
	m.exchanges = exchanges
	m.pairs = pairs
	m.catalogAt = time.Now()
	m.mu.Unlock()
}

type workerSpec struct {
	exchange   string
	symbol     string
	timeframes []string
	key        string
}

func (m *Manager) dispatch(ctx context.Context) {
	m.mu.RLock()
	cfg, hasConfig := m.liveCfg, m.hasConfig
	exchanges := append([]domain.Exchange(nil), m.exchanges...)
	pairs := append([]domain.TradingPair(nil), m.pairs...)
	m.mu.RUnlock()
	if !hasConfig {
		return
	}

	specs := map[string]workerSpec{}
	for _, ex := range exchanges {
		if !ex.Enabled {
			continue
		}
		adapter, ok := m.registry.Get(ex.Code)
		if !ok {
			continue
		}
		_, streamable := adapter.(exchange.StreamAdapter)
		for _, pair := range pairs {
			if !pair.Enabled {
				continue
			}
			if streamable {
				key := ex.Code + "|" + pair.Symbol + "|" + strings.Join(cfg.Timeframes, ",")
				specs[key] = workerSpec{exchange: ex.Code, symbol: pair.Symbol, timeframes: append([]string(nil), cfg.Timeframes...), key: key}
			}
			for _, tf := range cfg.Timeframes {
				m.maybeRun(ctx, streamTask{exchange: ex.Code, symbol: pair.Symbol, timeframe: tf})
			}
		}
	}
	m.reconcileWorkers(ctx, specs)
}

type workerStart struct {
	spec   workerSpec
	ctx    context.Context
	cancel context.CancelFunc
}

func (m *Manager) reconcileWorkers(ctx context.Context, specs map[string]workerSpec) {
	var started []workerStart
	m.mu.Lock()
	for key, cancel := range m.workers {
		if _, ok := specs[key]; !ok {
			cancel()
			delete(m.workers, key)
		}
	}
	for key, spec := range specs {
		if _, ok := m.workers[key]; ok {
			continue
		}
		workerCtx, cancel := context.WithCancel(ctx)
		m.workers[key] = cancel
		started = append(started, workerStart{spec: spec, ctx: workerCtx, cancel: cancel})
	}
	m.mu.Unlock()
	for _, item := range started {
		item := item
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			defer func() {
				m.mu.Lock()
				delete(m.workers, item.spec.key)
				m.mu.Unlock()
				item.cancel()
			}()
			m.runWorker(item.ctx, item.spec)
		}()
	}
}

func (m *Manager) runWorker(ctx context.Context, spec workerSpec) {
	adapter, ok := m.registry.Get(spec.exchange)
	if !ok {
		return
	}
	streamer, ok := adapter.(exchange.StreamAdapter)
	if !ok {
		return
	}
	backoff := 2 * time.Second
	attempt := 0
	for ctx.Err() == nil {
		attempt++
		m.markConnection(spec.exchange, spec.symbol, false, "connecting")
		m.log.Info("opening market websocket", "exchange", spec.exchange, "symbol", spec.symbol,
			"timeframes", strings.Join(spec.timeframes, ","), "attempt", attempt)
		err := streamer.Stream(ctx, spec.symbol, spec.timeframes, func(ev exchange.MarketEvent) {
			m.handleMarketEvent(ctx, ev)
		})
		if ctx.Err() != nil {
			return
		}
		m.markConnection(spec.exchange, spec.symbol, false, "reconnecting")
		m.log.Warn("market websocket disconnected", "exchange", spec.exchange, "symbol", spec.symbol,
			"error", err, "retry_in", backoff)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 30*time.Second {
			backoff *= 2
		}
	}
}

func (m *Manager) markConnection(exchangeCode, symbol string, connected bool, status string) {
	m.market.SetConnection(exchangeCode, symbol, connected, status)
}

func (m *Manager) handleMarketEvent(ctx context.Context, ev exchange.MarketEvent) {
	if ev.Exchange == "" || ev.Symbol == "" {
		return
	}
	switch ev.Kind {
	case "price":
		if _, changed := m.market.ApplyPrice(ev.Exchange, ev.Symbol, ev.Price, ev.EventTime, "websocket"); changed {
			m.maybePersistMarket(ev.Exchange, ev.Symbol, false)
			m.evaluateSymbol(ctx, ev.Exchange, ev.Symbol)
		}
	case "kline":
		if ev.Candle == nil {
			return
		}
		if ev.Price > 0 {
			m.market.ApplyPrice(ev.Exchange, ev.Symbol, ev.Price, ev.EventTime, "websocket-kline")
		}
		m.market.SetConnection(ev.Exchange, ev.Symbol, true, "live")
		m.maybePersistMarket(ev.Exchange, ev.Symbol, false)
		if ev.Candle.Closed {
			m.applyClosedCandle(ctx, streamTask{exchange: ev.Exchange, symbol: ev.Symbol, timeframe: ev.Timeframe}, *ev.Candle)
		} else {
			m.updateOpenCandle(ev.Exchange, ev.Symbol, ev.Timeframe, *ev.Candle)
		}
		m.evaluateSymbol(ctx, ev.Exchange, ev.Symbol)
	}
}

func (m *Manager) updateOpenCandle(exchangeCode, symbol, timeframe string, candle domain.Candle) {
	m.mu.RLock()
	ss, ok := m.streams[exchangeCode+"|"+symbol+"|"+timeframe]
	m.mu.RUnlock()
	if !ok {
		return
	}
	ss.mu.Lock()
	if ss.engine != nil && ss.ready {
		// Only accept a kline for the same candle or a newer one. An older kline
		// (a delayed or out-of-order event) used to replace the forming candle
		// and reintroduce stale high/low values, which then fed the provisional
		// calculations and the intrabar exit rule.
		if ss.openCandle == nil || !candle.OpenTime.Before(ss.openCandle.OpenTime) {
			cc := candle
			if ss.openCandle != nil && ss.openCandle.OpenTime.Equal(candle.OpenTime) {
				// Same candle: keep the widest range we have observed.
				cc.High = math.Max(cc.High, ss.openCandle.High)
				cc.Low = math.Min(cc.Low, ss.openCandle.Low)
			}
			ss.openCandle = &cc
		}
	}
	ss.mu.Unlock()
}

func (m *Manager) applyClosedCandle(ctx context.Context, task streamTask, candle domain.Candle) {
	m.mu.RLock()
	ss, ok := m.streams[task.exchange+"|"+task.symbol+"|"+task.timeframe]
	m.mu.RUnlock()
	if !ok {
		return
	}
	ss.mu.Lock()
	if ss.engine == nil || ss.inds == nil || !ss.ready {
		// The stream has no forward-only boundary yet. Buffer a bounded amount
		// and let the next full synchronization establish the boundary from a
		// complete candle set; buffered candles are never replayed as signals.
		if len(ss.pending) < 512 {
			ss.pending = append(ss.pending, candle)
		}
		ss.mu.Unlock()
		return
	}
	processed := m.processClosedLocked(ss, candle)
	if processed {
		m.persistSignalsLocked(ctx, task, ss, time.Now().UTC())
		m.evaluateLocked(ctx, task, ss, false)
		m.saveStateLocked(ctx, task, ss, time.Now().UTC())
	}
	ss.mu.Unlock()
	if processed {
		if err := m.store.UpsertCandles(ctx, []domain.Candle{candle}); err != nil {
			m.log.Warn("cache websocket candle failed", "error", err)
		}
	}
}

func (m *Manager) evaluateSymbol(ctx context.Context, exchangeCode, symbol string) {
	m.mu.RLock()
	type item struct {
		task streamTask
		ss   *streamRuntime
	}
	var items []item
	for key, ss := range m.streams {
		parts := strings.Split(key, "|")
		if len(parts) != 3 || parts[0] != exchangeCode || parts[1] != symbol {
			continue
		}
		items = append(items, item{task: streamTask{exchange: parts[0], symbol: parts[1], timeframe: parts[2]}, ss: ss})
	}
	m.mu.RUnlock()
	for _, it := range items {
		it.ss.mu.Lock()
		if it.ss.engine != nil && it.ss.ready {
			m.evaluateLocked(ctx, it.task, it.ss, false)
		}
		it.ss.mu.Unlock()
	}
}

func (m *Manager) maybeRun(ctx context.Context, task streamTask) {
	ss := m.stream(task)
	now := time.Now()
	ss.mu.Lock()
	due := ss.lastRun.IsZero() || time.Since(ss.lastRun) >= m.pollEvery(task.timeframe)
	ss.mu.Unlock()
	if !due {
		return
	}
	if !ss.runMu.TryLock() {
		return
	}
	ss.mu.Lock()
	ss.lastRun = now
	ss.mu.Unlock()

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		select {
		case m.sem <- struct{}{}:
			defer func() { <-m.sem }()
		case <-ctx.Done():
			ss.runMu.Unlock()
			return
		}
		defer ss.runMu.Unlock()
		m.runStream(ctx, task, ss, false)
	}()
}

func (m *Manager) pollEvery(timeframe string) time.Duration {
	base := m.cfg.LivePollInterval
	if base <= 0 {
		base = 5 * time.Second
	}
	switch timeframe {
	case domain.Timeframe5m:
		if base*2 < 6*time.Second {
			return 6 * time.Second
		}
		return base * 2
	case domain.Timeframe15m:
		if base*4 < 12*time.Second {
			return 12 * time.Second
		}
		return base * 4
	default:
		if base < 3*time.Second {
			return 3 * time.Second
		}
		return base
	}
}

func (m *Manager) stream(task streamTask) *streamRuntime {
	key := task.exchange + "|" + task.symbol + "|" + task.timeframe
	m.mu.Lock()
	defer m.mu.Unlock()
	ss, ok := m.streams[key]
	if !ok {
		ss = &streamRuntime{persisted: map[string]persistedSignal{}, snapshot: Snapshot{
			Exchange: task.exchange, Symbol: task.symbol, Timeframe: task.timeframe,
		}}
		m.streams[key] = ss
	}
	return ss
}

func (m *Manager) runStream(ctx context.Context, task streamTask, ss *streamRuntime, force bool) {
	if err := m.doRunStream(ctx, task, ss, force); err != nil {
		m.log.Error("live stream failed", "exchange", task.exchange, "symbol", task.symbol,
			"timeframe", task.timeframe, "error", err)
		m.publishError(task, ss, err)
	}
}

// doRunStream performs one synchronization cycle for a stream.
//
// The cycle has three distinct responsibilities, in order:
//
//  1. Initialize (first cycle, or after a configuration change): fetch warm-up
//     candles, feed them to the indicators only, establish the signal-generation
//     boundary, recover an active trade, then apply any candle that closed after
//     the boundary.
//  2. Incremental sync: fetch only the candles newer than the last processed
//     one and apply each exactly once. A candle that closed before the boundary
//     is applied to indicators but never to signal generation.
//  3. Evaluation: recompute price-dependent values, run intrabar exit rules on
//     live events only and publish the snapshot.
//
// No historical candle ever reaches the signal state machine as a fresh setup,
// so a restart cannot reconstruct historical signals.
func (m *Manager) doRunStream(ctx context.Context, task streamTask, ss *streamRuntime, force bool) error {
	m.mu.RLock()
	cfg := m.liveCfg
	hasConfig := m.hasConfig
	m.mu.RUnlock()
	if !hasConfig {
		return fmt.Errorf("live configuration is not loaded")
	}
	algoCfg := domain.LiveConfigToAlgo(cfg)
	if algoCfg.CTMAType == "" {
		algoCfg.CTMAType = "SMA"
	}
	if err := algoCfg.Validate(); err != nil {
		return fmt.Errorf("invalid live configuration: %w", err)
	}
	adapter, ok := m.registry.Get(task.exchange)
	if !ok {
		return fmt.Errorf("exchange %q is not available", task.exchange)
	}
	duration, err := domain.TimeframeDuration(task.timeframe)
	if err != nil {
		return err
	}
	now := time.Now().UTC()

	// REST ticker keeps 24h statistics fresh and acts as the price fallback
	// while a WebSocket is reconnecting. It never replaces a newer trade price.
	ticker, tickErr := adapter.FetchTicker(ctx, task.symbol)
	liveErr := ""
	if tickErr == nil {
		// A connected, fresh WebSocket price is authoritative. REST only fills
		// gaps and refreshes rolling stats; it must not move the canonical price
		// backwards.
		if row, ok := m.market.Get(task.exchange, task.symbol); ok && row.Connected && row.Price > 0 && !m.market.IsStale(row) {
			m.market.ApplyTickerStats(ticker)
		} else {
			m.market.ApplyTicker(ticker, "rest")
		}
		m.maybePersistMarket(task.exchange, task.symbol, force)
	} else {
		liveErr = "market ticker unavailable: " + tickErr.Error()
	}

	cfgHash := algorithm.ConfigFingerprint(algoCfg)

	ss.mu.Lock()
	needInit := !ss.initialized || ss.cfgHash != cfgHash || !ss.ready
	lastClosed := ss.lastClosed
	ss.mu.Unlock()

	var candles []domain.Candle
	if needInit {
		// Warm-up window: enough confirmed candles to make every rolling
		// indicator ready before the boundary is drawn.
		warmupBars := m.warmupCandles(algoCfg)
		start := now.Add(-time.Duration(warmupBars) * duration)
		candles, err = exchange.FetchRange(ctx, adapter, task.symbol, task.timeframe, start, now, warmupBars+200)
		if err != nil {
			return fmt.Errorf("fetch warm-up candles: %w", err)
		}
	} else {
		start := lastClosed
		if start.IsZero() {
			start = now.Add(-1000 * duration)
		}
		candles, err = exchange.FetchRange(ctx, adapter, task.symbol, task.timeframe, start, now, 10000)
		if err != nil {
			return fmt.Errorf("fetch candles: %w", err)
		}
	}

	ss.mu.Lock()
	defer ss.mu.Unlock()

	sort.Slice(candles, func(i, j int) bool { return candles[i].OpenTime.Before(candles[j].OpenTime) })

	if needInit {
		// Establish the boundary only after the market data for this stream has
		// been synchronized successfully. The readiness moment is this instant.
		readyAt := time.Now().UTC()
		var warmup []domain.Candle
		var pending []domain.Candle
		var openCandle *domain.Candle
		for i := range candles {
			c := candles[i]
			if c.Closed && !c.CloseTime.After(readyAt) {
				warmup = append(warmup, c)
			} else {
				cc := c
				openCandle = &cc
			}
		}
		// Keep only the newest candles for indicator warm-up; anything older
		// cannot influence a rolling window.
		limit := m.warmupCandles(algoCfg)
		if len(warmup) > limit {
			warmup = warmup[len(warmup)-limit:]
		}
		m.initializeLocked(ss, task, algoCfg, warmup, readyAt)
		if openCandle != nil {
			ss.openCandle = openCandle
		}
		for _, c := range ss.pending {
			pending = append(pending, c)
		}
		ss.pending = nil
		for _, c := range pending {
			if c.Closed && !c.CloseTime.After(readyAt) && (ss.lastClosed.IsZero() || c.OpenTime.After(ss.lastClosed)) {
				m.processClosedLocked(ss, c)
			}
		}
		m.log.Info("stream synchronized and ready for forward-only signals",
			"exchange", task.exchange, "symbol", task.symbol, "timeframe", task.timeframe,
			"session", ss.sessionID, "warmup_candles", ss.warmupCount,
			"signal_start", ss.boundary.SignalStart, "first_eligible_candle", ss.boundary.FirstEligibleCandleOpen,
			"recovered", ss.recovered)
		m.recordStreamReady()
	} else {
		seen := map[int64]struct{}{}
		var openCandle *domain.Candle
		for i := range candles {
			c := candles[i]
			if c.Closed && !c.CloseTime.After(now) {
				if !lastClosed.IsZero() && !c.OpenTime.After(lastClosed) {
					continue
				}
				if _, dup := seen[c.OpenTime.UnixMilli()]; dup {
					continue
				}
				seen[c.OpenTime.UnixMilli()] = struct{}{}
				m.processClosedLocked(ss, c)
			} else {
				cc := c
				openCandle = &cc
			}
		}
		if openCandle != nil && !openCandle.OpenTime.Before(ss.lastClosed) {
			ss.openCandle = openCandle
		}
	}

	if ss.lastCandle == nil {
		return fmt.Errorf("no closed candles available for %s %s %s", task.exchange, task.symbol, task.timeframe)
	}

	m.persistSignalsLocked(ctx, task, ss, now)
	m.persistSetupsLocked(ctx, ss)
	m.evaluateLocked(ctx, task, ss, force)
	m.saveStateLocked(ctx, task, ss, now)
	ss.engine.Prune(now.Add(-24 * time.Hour))

	if len(candles) > 0 {
		if err := m.store.UpsertCandles(ctx, candles); err != nil {
			m.log.Warn("cache candles failed", "error", err)
		}
	}
	if liveErr != "" {
		m.log.Debug("live ticker unavailable", "exchange", task.exchange, "symbol", task.symbol, "error", liveErr)
	}
	return nil
}

// processClosedLocked applies a confirmed candle exactly once, in ascending
// open-time order. Duplicate, delayed and out-of-order candles are ignored.
//
// Indicator state is always advanced, but the signal state machine only sees
// candles that closed at or after this stream's signal-generation boundary. A
// candle that was already complete when the engine initialized can therefore
// never open a setup.
func (m *Manager) processClosedLocked(ss *streamRuntime, candle domain.Candle) bool {
	if ss.engine == nil || ss.inds == nil || !ss.ready {
		return false
	}
	if !ss.lastClosed.IsZero() && !candle.OpenTime.After(ss.lastClosed) {
		return false
	}
	snap := ss.inds.Update(candle)
	if snap.HARSI.Ready && ss.boundary.QualifiesCandle(candle) {
		ss.engine.Process(strategy.InputFrom(candle, snap))
		ss.awaitingFirstCandle = false
	}
	ss.lastSnap = snap
	ss.lastClosed = candle.OpenTime
	cc := candle
	ss.lastCandle = &cc
	if ss.openCandle != nil && !ss.openCandle.OpenTime.After(candle.OpenTime) {
		ss.openCandle = nil
	}
	return true
}

// evaluateLocked recomputes every price-dependent value from the single
// authoritative market price, evaluates real-time extreme exits, persists
// throttled evaluation state and publishes a coherent snapshot.
func (m *Manager) evaluateLocked(ctx context.Context, task streamTask, ss *streamRuntime, force bool) {
	now := time.Now().UTC()
	marketRow, hasMarket := m.market.Get(task.exchange, task.symbol)
	price := marketRow.Price
	if price <= 0 && ss.lastCandle != nil {
		price = ss.lastCandle.Close
	}

	current := ss.engine.Current()
	critical := false

	// Engine state that must be published immediately: a trade that just closed
	// (through an intrabar extreme exit or a confirmed-candle exit) and a trade
	// that just opened. Without this the snapshot could lag up to the publish
	// interval and the UI would keep showing a completed trade as ACTIVE.
	prevState := ss.engine.State()
	prevActiveID := uuid.Nil
	if current != nil {
		prevActiveID = current.ID
	}

	// Real-time calculation mode: recalculate every indicator from the forming
	// candle and the latest price, on top of the confirmed baseline. The result
	// is published (and evaluated) below; the confirmed indicators and the
	// closed-candle strategy state are never touched by it.
	m.recalcProvisionalLocked(task, ss, price, now)

	// Extreme exit sensitivity evaluates the provisional intrabar oscillator
	// from the current open candle plus the latest market price. Confirmed
	// indicator state is never mutated by this preview.
	if current != nil && current.Status == domain.StatusActive && current.ExitTime == nil &&
		ss.engine.EffectiveExitSensitivity(current) == domain.ExitSensitivityExtreme && current.EntryPrice != nil && price > 0 {
		if open := currentOpenCandle(ss, task.timeframe, now); open != nil {
			cc := *open
			cc.Close = price
			if price > cc.High {
				cc.High = price
			}
			if price < cc.Low {
				cc.Low = price
			}
			preview := ss.inds.Preview(cc)
			// Forward-only: the intrabar rule only ever sees live price events
			// observed after the boundary. Replayed or stale events (market time
			// before the boundary) are ignored by ExitAtPrice.
			if preview.HARSI.Ready && ss.engine.ExitExtremeReached(current, preview.HARSI.Close) {
				in := strategy.InputFrom(cc, preview)
				at := now
				if hasMarket && !marketRow.MarketTime.IsZero() && !marketRow.MarketTime.Before(ss.boundary.SignalStart) {
					at = marketRow.MarketTime
				}
				// The rule that just fired is the intrabar one; record it as such
				// whatever the global calculation mode is.
				ss.engine.SetCalculationMode(domain.DataModeRealTime)
				if ss.engine.ExitAtPrice(in, price, at, "EXIT_EXTREME") {
					critical = true
					m.persistSignalsLocked(ctx, task, ss, now)
					m.persistSetupsLocked(ctx, ss)
				}
			}
		}
	}

	nowCurrent := ss.engine.Current()
	nowActiveID := uuid.Nil
	if nowCurrent != nil {
		nowActiveID = nowCurrent.ID
	}
	if ss.engine.State() != prevState || nowActiveID != prevActiveID {
		critical = true
		if ss.engine.State() != prevState && m.log != nil {
			m.log.Info("engine state changed", "exchange", task.exchange, "symbol", task.symbol,
				"timeframe", task.timeframe, "from", prevState, "to", ss.engine.State())
		}
	}
	if nowCurrent != nil && nowCurrent.ExitTime != nil && prevState != domain.StateIdle {
		critical = true
	}

	current = ss.engine.Current()
	if current != nil && current.Status == domain.StatusActive && current.EntryPrice != nil {
		quantity := 0.0
		if current.Quantity != nil {
			quantity = *current.Quantity
		}
		gross := current.Direction.Sign() * (price - *current.EntryPrice) * quantity
		pct := 0.0
		if current.Capital > 0 {
			pct = gross / current.Capital * 100
		}
		current.LastPrice = floatPtr(price)
		current.UnrealizedPnL = gross
		current.PnLPct = floatPtr(pct)
		// Evaluation bookkeeping only applies to a trade that is already
		// persisted. A trade restored in memory (or created by a unit test) has no
		// row yet, so writing it would be a no-op at best.
		if current.ID != uuid.Nil && m.store != nil && now.Sub(ss.lastEvalSave) >= time.Second {
			if err := m.store.UpdateSignalEvaluation(ctx, current.ID, price, gross, pct); err != nil {
				m.log.Warn("update live signal evaluation failed", "error", err)
			}
			ss.lastEvalSave = now
		}
	}

	cutoff := now.Add(-24 * time.Hour)
	var recent []domain.Signal
	signals := append([]*domain.Signal(nil), ss.engine.Signals()...)
	sort.Slice(signals, func(i, j int) bool { return signals[i].ExtremeTime.After(signals[j].ExtremeTime) })
	for _, sig := range signals {
		if sig.ExtremeTime.Before(cutoff) && sig != current {
			continue
		}
		clone := cloneSignal(sig)
		if clone == nil {
			continue
		}
		clone.Events = nil
		recent = append(recent, *clone)
		if len(recent) >= 12 {
			break
		}
	}

	active := current
	if active != nil && active.Status != domain.StatusActive {
		active = nil
	}

	m.mu.RLock()
	cfg := m.liveCfg
	m.mu.RUnlock()

	var exitPending *ExitPending
	if active != nil && active.ExitSensitivity == domain.ExitSensitivityRegular &&
		active.ExitExtremeTime != nil && ss.openCandle != nil && price > 0 {
		expected := "red"
		if active.Direction == domain.Long {
			expected = "green"
		}
		color := "red"
		if price >= ss.openCandle.Open {
			color = "green"
		}
		if color == expected {
			exitPending = &ExitPending{
				Since:         ss.openCandle.OpenTime,
				Price:         price,
				CandleColor:   color,
				ExpectedColor: expected,
				Message:       "Potential exit confirmation: the live candle has printed the required reversal colour; the trade completes when this candle closes.",
			}
		}
	}

	// In real-time mode the published indicator state is the provisional one, so
	// the UI and the strategy consume exactly the same numbers.
	calcMode := domain.DataModeCandleClose
	published := ss.lastSnap
	provisional := false
	if realTimeMode(cfg) && ss.provCalculated && ss.provSnap.HARSI.Ready {
		calcMode = domain.DataModeRealTime
		published = ss.provSnap
		provisional = true
	}

	ind := buildIndicatorSnapshot(published, cfg)
	priceSource := "market"
	if !hasMarket || marketRow.Price <= 0 {
		priceSource = "candle"
	}
	var sourceOpen time.Time
	if ss.provCalculated && provisional {
		sourceOpen = ss.provOpenTime
	} else if ss.lastCandle != nil {
		sourceOpen = ss.lastCandle.OpenTime
	}
	comparison := buildPriceComparison(task, price, priceSource, sourceOpen, ind, calcMode, marketRow.MarketTime, now)
	var provState *ProvisionalState
	if provisional && ss.provCalculated {
		c := domain.Candle{}
		if open := currentOpenCandle(ss, task.timeframe, now); open != nil {
			c = *open
			c.Close = ss.provPrice
			if ss.provPrice > c.High {
				c.High = ss.provPrice
			}
			if ss.provPrice < c.Low {
				c.Low = ss.provPrice
			}
		}
		provState = &ProvisionalState{
			Candle:       c,
			Mode:         domain.DataModeRealTime,
			CalculatedAt: ss.provUpdatedAt,
			Version:      comparison.Version,
			Price:        ss.provPrice,
		}
	}
	snap := Snapshot{
		Exchange:         task.exchange,
		Symbol:           task.symbol,
		Timeframe:        task.timeframe,
		CalculationMode:  calcMode,
		Provisional:      provisional,
		CalculatedAt:     now,
		Price:            price,
		Change24hPct:     marketRow.Change24hPct,
		High24h:          marketRow.High24h,
		Low24h:           marketRow.Low24h,
		Volume24h:        marketRow.Volume24h,
		MarketTime:       marketRow.MarketTime,
		Market:           marketRow,
		MarketStale:      m.market.IsStale(marketRow),
		UpdateID:         marketRow.UpdateID,
		Indicators:       ind,
		Comparison:       comparison,
		ProvisionalState: provState,
		State:            ss.engine.State(),
		RecentSignals:    nonNilSignals(recent),
		DevelopingSetups: nonNilSetups(developingSetups(ss.engine.Setups())),
		ExitPending:      exitPending,
		ForwardOnly:      m.forwardOnlyInfo(ss),
		UpdatedAt:        now,
	}
	if ss.lastCandle != nil {
		c := *ss.lastCandle
		snap.LastClosedCandle = &c
	}
	if ss.openCandle != nil {
		c := *ss.openCandle
		snap.OpenCandle = &c
	}
	if current != nil {
		snap.Direction = string(current.Direction)
		snap.Current = cloneSignal(current)
		if snap.Current != nil {
			snap.Current.Events = nil
		}
		if active != nil {
			snap.Active = cloneSignal(active)
			if snap.Active != nil {
				snap.Active.Events = nil
			}
		}
	}

	publish := force || critical || now.Sub(ss.lastPublish) >= 750*time.Millisecond
	if publish {
		ss.snapshot = snap
		ss.lastPublish = now
		m.hub.Publish(ws.NewEnvelope("snapshot", task.exchange, task.symbol, task.timeframe, snap))
		if exitPending != nil && snap.Active != nil {
			m.hub.Publish(ws.NewEnvelope("exit_pending", task.exchange, task.symbol, task.timeframe, map[string]any{
				"signal":  snap.Active,
				"pending": exitPending,
			}))
		}
	} else {
		ss.snapshot = snap
	}
}

// currentOpenCandle returns the candle that is forming right now.
//
// It used to give up after twice the timeframe without a fresh kline, which
// silently switched the intrabar rules off on a quiet market. Instead the stored
// candle is repaired against the clock: when the market has already moved on,
// a synthetic candle for the current bucket is derived from the last known
// price, so the provisional state always describes "now" and never a candle
// that closed hours ago.
func currentOpenCandle(ss *streamRuntime, timeframe string, now time.Time) *domain.Candle {
	duration, err := domain.TimeframeDuration(timeframe)
	if err != nil {
		return nil
	}
	if ss.openCandle != nil && now.Sub(ss.openCandle.OpenTime) <= 2*duration {
		return ss.openCandle
	}
	price := ss.provPrice
	if price <= 0 && ss.openCandle != nil && ss.openCandle.Close > 0 {
		price = ss.openCandle.Close
	}
	if price <= 0 && ss.lastCandle != nil && ss.lastCandle.Close > 0 {
		price = ss.lastCandle.Close
	}
	if price <= 0 {
		// Without a price there is nothing to repair the candle with; a candle
		// this old must not be evaluated at all.
		return nil
	}
	bucket := now.UTC().Truncate(duration)
	if ss.openCandle != nil && ss.openCandle.OpenTime.After(bucket) {
		// The stored candle is newer than the clock: trust it.
		return ss.openCandle
	}
	return &domain.Candle{
		Exchange:  ss.snapshot.Exchange,
		Symbol:    ss.snapshot.Symbol,
		Timeframe: timeframe,
		OpenTime:  bucket,
		CloseTime: bucket.Add(duration),
		Open:      price,
		High:      price,
		Low:       price,
		Close:     price,
	}
}

// recalcProvisionalLocked recalculates every indicator from the forming candle.
//
// The provisional state is always derived from the confirmed baseline plus the
// current forming candle, never from the previous provisional result: applying a
// tick on top of an earlier tick would compound the candle's own values. The
// confirmed indicators are only cloned, never advanced.
func (m *Manager) recalcProvisionalLocked(task streamTask, ss *streamRuntime, price float64, now time.Time) {
	if ss.inds == nil || !ss.ready {
		return
	}
	if price > 0 {
		ss.provPrice = price
	}
	if ss.provPrice <= 0 {
		return
	}
	open := currentOpenCandle(ss, task.timeframe, now)
	if open == nil {
		ss.provCalculated = false
		ss.provSnap = strategy.Snapshot{}
		return
	}
	cc := *open
	// The live price is the authoritative last trade, so it drives the forming
	// candle's close and extends its range when it trades outside it.
	cc.Close = ss.provPrice
	if ss.provPrice > cc.High {
		cc.High = ss.provPrice
	}
	if ss.provPrice < cc.Low {
		cc.Low = ss.provPrice
	}
	if cc.Open <= 0 {
		cc.Open = ss.provPrice
	}
	// Volume only ever grows while the candle is forming.
	if ss.lastCandle != nil && ss.lastCandle.OpenTime.Equal(cc.OpenTime) && cc.Volume < ss.lastCandle.Volume {
		cc.Volume = ss.lastCandle.Volume
	}

	ss.provSnap = ss.inds.Preview(cc)
	ss.provOpenTime = cc.OpenTime
	ss.provUpdatedAt = now
	ss.provCalculated = ss.provSnap.HARSI.Ready
}

// realTimeMode reports whether the configured calculation mode is real-time.
func realTimeMode(cfg domain.LiveConfig) bool {
	return cfg.DataMode == domain.DataModeRealTime
}

func (m *Manager) persistSignalsLocked(ctx context.Context, task streamTask, ss *streamRuntime, now time.Time) {
	cutoff := now.Add(-24 * time.Hour)
	current := ss.engine.Current()
	for _, sig := range ss.engine.Signals() {
		if sig.ExtremeTime.Before(cutoff) && sig != current {
			continue
		}
		key := signalKey(sig)
		hash := signalHash(sig)
		prev, ok := ss.persisted[key]
		if ok && prev.hash == hash && prev.id != uuid.Nil {
			sig.ID = prev.id
			continue
		}
		// Forward-only provenance. A setup can only reach this point through a
		// qualifying event after the boundary, but the record is stamped from the
		// boundary regardless so history can always be attributed and audited.
		if sig.GenerationMode == "" {
			sig.GenerationMode = domain.GenerationModeForward
		}
		if sig.SessionID == "" {
			sig.SessionID = ss.sessionID
		}
		if sig.GeneratedAt == nil {
			generatedAt := now.UTC()
			sig.GeneratedAt = &generatedAt
		}
		if sig.SourceEventTime == nil && sig.ExtremeCandle != nil {
			sourceTime := ss.boundary.SourceTime(*sig.ExtremeCandle)
			sig.SourceEventTime = &sourceTime
		}
		id, err := m.store.UpsertSignal(ctx, sig, sig.Events)
		if err != nil {
			m.log.Warn("persist live signal failed", "error", err, "signal", key)
			continue
		}
		ss.persisted[key] = persistedSignal{hash: hash, id: id}
		clone := cloneSignal(sig)
		if clone != nil {
			clone.Events = nil
			m.hub.Publish(ws.NewEnvelope("signal", task.exchange, task.symbol, task.timeframe, clone))
		}
	}
}

// developingSetups dereferences the engine's setup pointers for the snapshot.
func developingSetups(list []*domain.Setup) []domain.Setup {
	out := make([]domain.Setup, 0, len(list))
	for _, st := range list {
		if st == nil {
			continue
		}
		out = append(out, *st)
	}
	return out
}

// persistSetupsLocked writes the developing setups of a stream so a restart can
// continue them. Only non-terminal setups are written; terminal ones are kept by
// the signal they produced and by the audit row itself.
func (m *Manager) persistSetupsLocked(ctx context.Context, ss *streamRuntime) {
	if m.store == nil {
		return
	}
	for _, st := range ss.engine.Setups() {
		if err := m.store.UpsertSetup(ctx, st); err != nil {
			m.log.Warn("persist setup failed", "error", err, "setup", st.ID, "state", st.State)
		}
	}
}

func (m *Manager) saveStateLocked(ctx context.Context, task streamTask, ss *streamRuntime, now time.Time) {
	if now.Sub(ss.lastStateSave) < 30*time.Second {
		return
	}
	price := 0.0
	if row, ok := m.market.Get(task.exchange, task.symbol); ok {
		price = row.Price
	}
	if price <= 0 && ss.lastCandle != nil {
		price = ss.lastCandle.Close
	}
	m.mu.RLock()
	cfg := m.liveCfg
	m.mu.RUnlock()
	state := map[string]any{
		"state":      ss.engine.State(),
		"price":      price,
		"lastClosed": ss.lastClosed,
		"indicators": buildIndicatorSnapshot(ss.lastSnap, cfg),
		"updatedAt":  now,
		// Forward-only provenance: which session produced this state and from
		// which boundary. The state is informational; indicator state is rebuilt
		// from historical candles on restart, never replayed into signals.
		"sessionId":               ss.sessionID,
		"signalStartAt":           ss.boundary.SignalStart,
		"firstEligibleCandleOpen": ss.boundary.FirstEligibleCandleOpen,
		"warmupCandles":           ss.warmupCount,
	}
	if current := ss.engine.Current(); current != nil {
		state["current"] = map[string]any{
			"direction":       current.Direction,
			"status":          current.Status,
			"state":           current.State,
			"extreme":         current.ExtremeTime,
			"exitSensitivity": current.ExitSensitivity,
		}
	}
	if err := m.store.SaveLiveState(ctx, task.exchange, task.symbol, task.timeframe, ss.lastClosed, state); err != nil {
		m.log.Warn("save live state failed", "error", err)
	}
	ss.lastStateSave = now
}

func (m *Manager) maybePersistMarket(exchangeCode, symbol string, force bool) {
	key := exchangeCode + "|" + symbol
	m.mu.Lock()
	last := m.marketSaveAt[key]
	if !force && time.Since(last) < 2*time.Second {
		m.mu.Unlock()
		return
	}
	m.marketSaveAt[key] = time.Now()
	m.mu.Unlock()
	row, ok := m.market.Get(exchangeCode, symbol)
	if !ok || row.Price <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := m.store.SaveMarketPrices(ctx, []domain.MarketPriceSnapshot{row}); err != nil {
		m.log.Warn("persist market price failed", "error", err)
	}
}

func (m *Manager) publishError(task streamTask, ss *streamRuntime, err error) {
	now := time.Now().UTC()
	ss.mu.Lock()
	snap := ss.snapshot
	if snap.Exchange == "" {
		snap = Snapshot{Exchange: task.exchange, Symbol: task.symbol, Timeframe: task.timeframe}
	}
	snap.Error = err.Error()
	snap.UpdatedAt = now
	ss.snapshot = snap
	ss.mu.Unlock()
	m.hub.Publish(ws.NewEnvelope("error", task.exchange, task.symbol, task.timeframe, map[string]any{"message": err.Error()}))
	m.hub.Publish(ws.NewEnvelope("snapshot", task.exchange, task.symbol, task.timeframe, snap))
}

// Refresh performs one application-wide refresh cycle. Concurrent callers share
// the in-flight cycle instead of launching duplicate work. Every stream in the
// report carries the same update id.
func (m *Manager) Refresh(ctx context.Context) RefreshReport {
	m.refreshMu.Lock()
	if ch := m.refreshInFlight; ch != nil {
		m.refreshMu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
		}
		m.refreshMu.Lock()
		var report RefreshReport
		if m.lastRefresh != nil {
			report = *m.lastRefresh
		}
		m.refreshMu.Unlock()
		return report
	}
	done := make(chan struct{})
	m.refreshInFlight = done
	m.refreshMu.Unlock()

	report := m.performRefresh(ctx)

	m.refreshMu.Lock()
	m.lastRefresh = &report
	m.refreshInFlight = nil
	close(done)
	m.refreshMu.Unlock()
	return report
}

func (m *Manager) performRefresh(ctx context.Context) RefreshReport {
	updateID := uuid.NewString()
	started := time.Now().UTC()
	report := RefreshReport{UpdateID: updateID, StartedAt: started, Streams: []RefreshStreamResult{}, Errors: []string{}}

	m.reloadConfig(ctx)
	m.loadCatalog(ctx)

	m.mu.RLock()
	cfg := m.liveCfg
	hasConfig := m.hasConfig
	exchanges := append([]domain.Exchange(nil), m.exchanges...)
	pairs := append([]domain.TradingPair(nil), m.pairs...)
	m.mu.RUnlock()
	if !hasConfig {
		report.Errors = append(report.Errors, "live configuration is not loaded")
		report.CompletedAt = time.Now().UTC()
		report.DurationMs = report.CompletedAt.Sub(started).Milliseconds()
		return report
	}

	type taskResult struct {
		task streamTask
		err  error
	}
	var mu sync.Mutex
	var tasks []streamTask
	for _, ex := range exchanges {
		if !ex.Enabled {
			continue
		}
		if _, ok := m.registry.Get(ex.Code); !ok {
			continue
		}
		for _, pair := range pairs {
			if !pair.Enabled {
				continue
			}
			for _, tf := range cfg.Timeframes {
				tasks = append(tasks, streamTask{exchange: ex.Code, symbol: pair.Symbol, timeframe: tf})
			}
		}
	}

	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	results := make([]taskResult, 0, len(tasks))
	for _, task := range tasks {
		task := task
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				mu.Lock()
				results = append(results, taskResult{task: task, err: ctx.Err()})
				mu.Unlock()
				return
			}
			ss := m.stream(task)
			ss.runMu.Lock()
			err := m.doRunStream(ctx, task, ss, true)
			ss.runMu.Unlock()
			mu.Lock()
			results = append(results, taskResult{task: task, err: err})
			mu.Unlock()
		}()
	}
	wg.Wait()

	sort.Slice(results, func(i, j int) bool {
		a, b := results[i].task, results[j].task
		if a.exchange != b.exchange {
			return a.exchange < b.exchange
		}
		if a.symbol != b.symbol {
			return a.symbol < b.symbol
		}
		return a.timeframe < b.timeframe
	})
	for _, res := range results {
		row, _ := m.market.Get(res.task.exchange, res.task.symbol)
		result := RefreshStreamResult{
			Exchange:   res.task.exchange,
			Symbol:     res.task.symbol,
			Timeframe:  res.task.timeframe,
			Price:      row.Price,
			UpdateID:   updateID,
			MarketTime: row.MarketTime,
		}
		if res.err != nil {
			result.Error = res.err.Error()
			report.Errors = append(report.Errors, fmt.Sprintf("%s %s %s: %v", res.task.exchange, res.task.symbol, res.task.timeframe, res.err))
		}
		report.Streams = append(report.Streams, result)
	}

	snapshots := m.Snapshots()
	report.SnapshotCount = len(snapshots)
	report.CompletedAt = time.Now().UTC()
	report.DurationMs = report.CompletedAt.Sub(report.StartedAt).Milliseconds()
	m.hub.Publish(ws.NewEnvelope("refresh", "", "", "", map[string]any{
		"report":    report,
		"snapshots": snapshots,
	}))
	return report
}

func (m *Manager) Markets() []domain.MarketPriceSnapshot {
	return m.market.All()
}

func signalKey(s *domain.Signal) string {
	return fmt.Sprintf("%s|%s|%d", s.ConfigHash, s.Direction, s.ExtremeTime.UnixMilli())
}

func signalHash(s *domain.Signal) string {
	c := *s
	c.ID = uuid.Nil
	c.LastPrice = nil
	c.UnrealizedPnL = 0
	c.PnLPct = nil
	c.Events = nil
	c.CreatedAt = time.Time{}
	c.UpdatedAt = time.Time{}
	raw, _ := json.Marshal(c)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

func cloneSignal(s *domain.Signal) *domain.Signal {
	if s == nil {
		return nil
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return nil
	}
	var out domain.Signal
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return &out
}

// nonNilSignals keeps the snapshot contract stable for the panel: a stream with
// no signal in the window publishes an empty list, never null. The frontend
// iterates this array unconditionally.
func nonNilSignals(in []domain.Signal) []domain.Signal {
	if in == nil {
		return []domain.Signal{}
	}
	return in
}

// nonNilSetups is the same guarantee for the developing setups.
func nonNilSetups(in []domain.Setup) []domain.Setup {
	if in == nil {
		return []domain.Setup{}
	}
	return in
}

func floatPtr(v float64) *float64 { return &v }

// buildPriceComparison assembles the single authoritative price-versus-EMA
// comparison. The values come from the same snapshot the strategy consumes, so
// the panel can never show a different comparison from the one that gated an
// entry.
func buildPriceComparison(task streamTask, price float64, priceSource string, candleOpenTime time.Time,
	ind IndicatorSnapshot, mode string, priceTime, now time.Time) *PriceComparison {
	if ind.PriceEMA <= 0 && !ind.PriceEMAReady {
		return nil
	}
	delta := price - ind.PriceEMA
	deltaPct := 0.0
	if ind.PriceEMA > 0 {
		deltaPct = delta / ind.PriceEMA * 100
	}
	// The result is derived here from the price and the EMA itself, at full
	// precision. It is never copied from the CT Volume candle colour or from a
	// rounded display value, so the two comparisons cannot contaminate each
	// other.
	result := indicators.PricePosition(price, ind.PriceEMA)
	version := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%s|%.10f|%.10f|%s",
		task.exchange, task.symbol, task.timeframe, price, ind.PriceEMA, mode)))
	return &PriceComparison{
		Price:     price,
		EMA:       ind.PriceEMA,
		EMAReady:  ind.PriceEMAReady,
		Result:    result,
		Delta:     delta,
		DeltaPct:  deltaPct,
		Symbol:    task.symbol,
		Timeframe: task.timeframe,
		Mode:      mode,
		PriceTime: priceTime,
		Version:   hex.EncodeToString(version[:6]),

		PriceSource:      priceSource,
		CandleOpenTime:   candleOpenTime,
		CTVolumeA:        ind.CTVolumeA,
		CTVolumeB:        ind.CTVolumeB,
		CTVolumeRelation: ind.CTVolumeRelation,
		CTColor:          ind.CTColor,
		CalculatedAt:     now,
		Exchange:         task.exchange,
	}
}

func buildIndicatorSnapshot(s strategy.Snapshot, cfg domain.LiveConfig) IndicatorSnapshot {
	h := s.HARSI
	ct := s.CT
	return IndicatorSnapshot{
		Ready:         h.Ready,
		HARSIOpen:     h.Open,
		HARSIClose:    h.Close,
		HARSIRSI:      h.RSI,
		HARSIRawRSI:   h.RawRSI,
		HARSIColor:    h.Color,
		Oscillator:    h.Close,
		ExtremeZone:   indicators.ExtremeZone(h.Close, cfg.EntrySensitivity, cfg.UpperBand, cfg.UpperExtreme, cfg.LowerBand, cfg.LowerExtreme),
		CTVolume:      ct.Volume,
		CTVolumeMA:    ct.VolumeMA,
		CTMAReady:     ct.Ready,
		CTColor:       ct.CandleColor,
		PriceEMA:      ct.PriceEMA,
		PriceEMAReady: ct.PriceEMAReady,
		PricePosition: ct.PricePosition,
		VolumeAboveMA: ct.VolumeAboveMA,

		CTVolumeA:        ct.SourceClose,
		CTVolumeB:        ct.SourceOpen,
		CTVolumeRelation: ctVolumeRelation(ct.SourceClose, ct.SourceOpen),
		CTSourceOpen:     ct.SourceOpen,
		CTSourceClose:    ct.SourceClose,
		CTSourceVolume:   ct.Volume,
	}
}

// ctVolumeRelation renders CT Volume's A-versus-B comparison. A is the CT
// candle's close and B its open, taken from the same source candle that fed the
// CT Volume indicator. It is a separate comparison from price-versus-EMA(30) and
// neither one is derived from the other.
func ctVolumeRelation(a, b float64) string {
	switch {
	case a > b:
		return "A_GT_B"
	case a < b:
		return "A_LT_B"
	default:
		return "A_EQ_B"
	}
}

func (m *Manager) initialSnapshots(exchange, symbol, timeframe string) []ws.Envelope {
	m.mu.RLock()
	streams := make([]*streamRuntime, 0, len(m.streams))
	for _, ss := range m.streams {
		streams = append(streams, ss)
	}
	m.mu.RUnlock()

	out := make([]ws.Envelope, 0, len(streams))
	for _, ss := range streams {
		ss.mu.Lock()
		snap := ss.snapshot
		ss.mu.Unlock()
		if snap.Exchange == "" {
			continue
		}
		if exchange != "" && snap.Exchange != exchange {
			continue
		}
		if symbol != "" && snap.Symbol != symbol {
			continue
		}
		if timeframe != "" && snap.Timeframe != timeframe {
			continue
		}
		out = append(out, ws.NewEnvelope("snapshot", snap.Exchange, snap.Symbol, snap.Timeframe, snap))
		if len(out) >= 100 {
			break
		}
	}
	return out
}

func (m *Manager) Snapshots() []Snapshot {
	m.mu.RLock()
	streams := make([]*streamRuntime, 0, len(m.streams))
	for _, ss := range m.streams {
		streams = append(streams, ss)
	}
	m.mu.RUnlock()

	out := make([]Snapshot, 0, len(streams))
	for _, ss := range streams {
		ss.mu.Lock()
		snap := ss.snapshot
		ss.mu.Unlock()
		if snap.Exchange != "" {
			out = append(out, snap)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Exchange != out[j].Exchange {
			return out[i].Exchange < out[j].Exchange
		}
		if out[i].Symbol != out[j].Symbol {
			return out[i].Symbol < out[j].Symbol
		}
		return out[i].Timeframe < out[j].Timeframe
	})
	return out
}

func (m *Manager) Snapshot(exchange, symbol, timeframe string) (Snapshot, bool) {
	m.mu.RLock()
	ss, ok := m.streams[exchange+"|"+symbol+"|"+timeframe]
	m.mu.RUnlock()
	if !ok {
		return Snapshot{}, false
	}
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if ss.snapshot.Exchange == "" {
		return Snapshot{}, false
	}
	return ss.snapshot, true
}

func (m *Manager) Config() (domain.LiveConfig, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.liveCfg, m.hasConfig
}
