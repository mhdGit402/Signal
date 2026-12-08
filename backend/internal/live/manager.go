package live

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"sort"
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
	mu            sync.Mutex
	running       bool
	lastRun       time.Time
	snapshot      Snapshot
	initialized   bool
	cfgHash       string
	engine        *algorithm.Engine
	inds          *strategy.IndicatorSet
	lastClosed    time.Time
	lastCandle    *domain.Candle
	openCandle    *domain.Candle
	lastSnap      strategy.Snapshot
	persisted     map[string]persistedSignal
	lastStateSave time.Time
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

	reloadCh chan struct{}
	sem      chan struct{}
	wg       sync.WaitGroup
}

func New(cfg config.Config, st *store.Store, registry *exchange.Registry, hub *ws.Hub, log *slog.Logger) *Manager {
	m := &Manager{
		cfg:      cfg,
		store:    st,
		registry: registry,
		hub:      hub,
		log:      log.With("component", "live"),
		streams:  map[string]*streamRuntime{},
		reloadCh: make(chan struct{}, 1),
		sem:      make(chan struct{}, 8),
	}
	hub.SetInitialSnapshot(m.initialSnapshots)
	return m
}

func (m *Manager) Start(ctx context.Context) {
	m.reloadConfig(ctx)
	m.loadCatalog(ctx)
	m.dispatch(ctx)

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

func (m *Manager) dispatch(ctx context.Context) {
	m.mu.RLock()
	cfg, hasConfig := m.liveCfg, m.hasConfig
	exchanges := append([]domain.Exchange(nil), m.exchanges...)
	pairs := append([]domain.TradingPair(nil), m.pairs...)
	m.mu.RUnlock()
	if !hasConfig {
		return
	}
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
				m.maybeRun(ctx, streamTask{exchange: ex.Code, symbol: pair.Symbol, timeframe: tf})
			}
		}
	}
}

func (m *Manager) maybeRun(ctx context.Context, task streamTask) {
	ss := m.stream(task)
	now := time.Now()
	ss.mu.Lock()
	if ss.running || (!ss.lastRun.IsZero() && time.Since(ss.lastRun) < m.pollEvery(task.timeframe)) {
		ss.mu.Unlock()
		return
	}
	ss.running = true
	ss.lastRun = now
	ss.mu.Unlock()

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		select {
		case m.sem <- struct{}{}:
			defer func() { <-m.sem }()
		case <-ctx.Done():
			ss.mu.Lock()
			ss.running = false
			ss.mu.Unlock()
			return
		}
		m.runStream(ctx, task, ss)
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

func (m *Manager) runStream(ctx context.Context, task streamTask, ss *streamRuntime) {
	defer func() {
		ss.mu.Lock()
		ss.running = false
		ss.mu.Unlock()
	}()
	if err := m.doRunStream(ctx, task, ss); err != nil {
		m.log.Error("live stream failed", "exchange", task.exchange, "symbol", task.symbol,
			"timeframe", task.timeframe, "error", err)
		m.publishError(task, ss, err)
	}
}

func (m *Manager) doRunStream(ctx context.Context, task streamTask, ss *streamRuntime) error {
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
	cfgHash := algorithm.ConfigFingerprint(algoCfg)

	ss.mu.Lock()
	if !ss.initialized || ss.cfgHash != cfgHash {
		ss.engine = algorithm.New(algoCfg, task.exchange, task.symbol, task.timeframe)
		ss.inds = strategy.NewIndicatorSet(algoCfg)
		ss.initialized = true
		ss.cfgHash = cfgHash
		ss.lastClosed = time.Time{}
		ss.lastCandle = nil
		ss.openCandle = nil
		ss.lastSnap = strategy.Snapshot{}
		ss.persisted = map[string]persistedSignal{}
	}
	lastClosed := ss.lastClosed
	ss.mu.Unlock()

	start := now.Add(-1000 * duration)
	if !lastClosed.IsZero() {
		start = lastClosed
	}
	candles, err := exchange.FetchRange(ctx, adapter, task.symbol, task.timeframe, start, now, 10000)
	if err != nil {
		return fmt.Errorf("fetch candles: %w", err)
	}

	var newClosed []domain.Candle
	var openCandle *domain.Candle
	for i := range candles {
		c := candles[i]
		if c.Closed && !c.CloseTime.After(now) {
			if lastClosed.IsZero() || c.OpenTime.After(lastClosed) {
				newClosed = append(newClosed, c)
			}
		} else {
			cc := c
			openCandle = &cc
		}
	}
	if openCandle != nil {
		ss.openCandle = openCandle
	}
	if len(newClosed) > 0 {
		for i := range newClosed {
			c := newClosed[i]
			snap := ss.inds.Update(c)
			if snap.HARSI.Ready {
				ss.engine.Process(strategy.InputFrom(c, snap))
			}
			ss.lastSnap = snap
			cc := c
			ss.lastCandle = &cc
		}
		ss.lastClosed = newClosed[len(newClosed)-1].OpenTime
		if err := m.store.UpsertCandles(ctx, newClosed); err != nil {
			m.log.Warn("cache candles failed", "error", err)
		}
	}
	if ss.lastCandle == nil {
		return fmt.Errorf("no closed candles available for %s %s %s", task.exchange, task.symbol, task.timeframe)
	}

	m.persistSignals(ctx, task, ss, now)

	price := ss.lastCandle.Close
	ticker, tickErr := adapter.FetchTicker(ctx, task.symbol)
	liveErr := ""
	if tickErr == nil && ticker.Price > 0 {
		price = ticker.Price
	} else if tickErr != nil {
		liveErr = "market ticker unavailable: " + tickErr.Error()
	}

	current := ss.engine.Current()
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
		current.LastPrice = &price
		current.UnrealizedPnL = gross
		current.PnLPct = &pct
		if current.ID != uuid.Nil {
			if err := m.store.UpdateSignalEvaluation(ctx, current.ID, price, gross, pct); err != nil {
				m.log.Warn("update live signal evaluation failed", "error", err)
			}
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

	ind := buildIndicatorSnapshot(ss.lastSnap, cfg)
	active := current
	if active != nil && active.Status != domain.StatusActive {
		active = nil
	}

	var exitPending *ExitPending
	if active != nil && active.ExitExtremeTime != nil && ss.openCandle != nil &&
		ss.openCandle.OpenTime.After(ss.lastClosed.Add(-duration)) {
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

	snap := Snapshot{
		Exchange:      task.exchange,
		Symbol:        task.symbol,
		Timeframe:     task.timeframe,
		Price:         price,
		Change24hPct:  ticker.Change24hPct,
		High24h:       ticker.High24h,
		Low24h:        ticker.Low24h,
		Volume24h:     ticker.Volume24h,
		MarketTime:    ticker.Time,
		Indicators:    ind,
		State:         ss.engine.State(),
		RecentSignals: recent,
		ExitPending:   exitPending,
		Error:         liveErr,
		UpdatedAt:     now,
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

	ss.mu.Lock()
	ss.snapshot = snap
	lastStateSave := ss.lastStateSave
	ss.mu.Unlock()

	m.hub.Publish(ws.NewEnvelope("snapshot", task.exchange, task.symbol, task.timeframe, snap))
	if exitPending != nil && snap.Active != nil {
		m.hub.Publish(ws.NewEnvelope("exit_pending", task.exchange, task.symbol, task.timeframe, map[string]any{
			"signal":  snap.Active,
			"pending": exitPending,
		}))
	}

	if time.Since(lastStateSave) > 30*time.Second {
		state := map[string]any{
			"state":      ss.engine.State(),
			"price":      price,
			"lastClosed": ss.lastClosed,
			"indicators": ind,
			"updatedAt":  now,
		}
		if current != nil {
			state["current"] = map[string]any{
				"direction": current.Direction,
				"status":    current.Status,
				"state":     current.State,
				"extreme":   current.ExtremeTime,
			}
		}
		if err := m.store.SaveLiveState(ctx, task.exchange, task.symbol, task.timeframe, ss.lastClosed, state); err != nil {
			m.log.Warn("save live state failed", "error", err)
		}
		ss.mu.Lock()
		ss.lastStateSave = now
		ss.mu.Unlock()
	}

	ss.engine.Prune(cutoff)
	return nil
}

func (m *Manager) persistSignals(ctx context.Context, task streamTask, ss *streamRuntime, now time.Time) {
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
		ExtremeZone:   indicators.ExtremeZone(h.Close, cfg.Sensitivity, cfg.UpperBand, cfg.UpperExtreme, cfg.LowerBand, cfg.LowerExtreme),
		CTVolume:      ct.Volume,
		CTVolumeMA:    ct.VolumeMA,
		CTMAReady:     ct.Ready,
		CTColor:       ct.CandleColor,
		PriceEMA:      ct.PriceEMA,
		PriceEMAReady: ct.PriceEMAReady,
		PricePosition: ct.PricePosition,
		VolumeAboveMA: ct.VolumeAboveMA,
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
