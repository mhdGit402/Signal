package live

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/signal-platform/backend/internal/algorithm"
	"github.com/signal-platform/backend/internal/domain"
	"github.com/signal-platform/backend/internal/store"
	"github.com/signal-platform/backend/internal/strategy"
)

// Engine lifecycle states, reported by GET /live/session.
const (
	SessionStatusInitializing = "initializing"
	SessionStatusSyncing      = "syncing"
	SessionStatusReady        = "ready"
	SessionStatusDegraded     = "degraded"
	SessionStatusStopped      = "stopped"
)

// Startup phases, in order. A stream only becomes ready after the phase that
// establishes its signal-generation boundary.
const (
	PhaseConnecting    = "connecting"
	PhaseSynchronizing = "synchronizing"
	PhaseInitializing  = "initializing"
	PhaseReady         = "ready"
	PhaseFailed        = "failed"
)

// StreamStatus is the forward-only startup state of one stream. It is the
// operator-facing answer to "which candle may produce the next signal?".
type StreamStatus struct {
	Exchange   string     `json:"exchange"`
	Symbol     string     `json:"symbol"`
	Timeframe  string     `json:"timeframe"`
	Phase      string     `json:"phase"`
	Ready      bool       `json:"ready"`
	SessionID  string     `json:"sessionId,omitempty"`
	ReadyAt    *time.Time `json:"readyAt,omitempty"`
	SignalFrom *time.Time `json:"signalStartAt,omitempty"`
	// FirstEligibleCandleOpen is the open time of the first candle that may
	// drive a candle-close signal in this session.
	FirstEligibleCandleOpen *time.Time `json:"firstEligibleCandleOpen,omitempty"`
	// LastProcessedCandle is the newest confirmed candle applied to indicators.
	LastProcessedCandle *time.Time `json:"lastProcessedCandleOpen,omitempty"`
	// WarmupCandles is how many confirmed candles were fed to indicators
	// without any signal evaluation.
	WarmupCandles int `json:"warmupCandles"`
	// RecoveredSignalID is set when an active trade survived a restart.
	RecoveredSignalID string `json:"recoveredSignalId,omitempty"`
	// AwaitingFirstCandle is true until a candle that closed after the boundary
	// has been processed.
	AwaitingFirstCandle bool      `json:"awaitingFirstCandle"`
	Error               string    `json:"error,omitempty"`
	UpdatedAt           time.Time `json:"updatedAt"`
}

// EngineSession is the manager-level view of the running application session.
type EngineSession struct {
	SessionID  string         `json:"sessionId"`
	StartedAt  time.Time      `json:"startedAt"`
	ReadyAt    *time.Time     `json:"readyAt,omitempty"`
	SignalFrom *time.Time     `json:"signalStartAt,omitempty"`
	Status     string         `json:"status"`
	Mode       string         `json:"mode"`
	Skew       string         `json:"boundarySkew"`
	Warmup     int            `json:"warmupCandles"`
	Streams    []StreamStatus `json:"streams"`
	Count      int            `json:"count"`
	ReadyCount int            `json:"readyCount"`
	// Recovered marks a process that restarted into an existing session: active
	// trades were recovered and no signal was regenerated for history.
	Recovered bool      `json:"recovered"`
	ServerNow time.Time `json:"serverTime"`
}

type sessionState struct {
	id         string
	startedAt  time.Time
	readyAt    *time.Time
	status     string
	recovered  bool
	configHash string
}

// Version is stamped on every session row. It is set once from main so the
// session table records which build produced each forward-only boundary.
var Version = "dev"

// Startup begins the forward-only engine: it loads configuration, restores
// persisted state, establishes the session and synchronizes every configured
// stream before any market event is evaluated.
func (m *Manager) Startup(ctx context.Context) {
	m.mu.Lock()
	if m.session == nil {
		m.session = &sessionState{
			id:        uuid.NewString(),
			startedAt: time.Now().UTC(),
			status:    SessionStatusInitializing,
		}
	}
	session := m.session
	m.mu.Unlock()

	m.restoreMarket(ctx)
	m.reloadConfig(ctx)
	m.loadCatalog(ctx)

	// A process that starts with an active trade in the database is a restart
	// of an existing session, not a fresh one. The distinction is reported to
	// operators and recorded on the session row; the forward-only boundary is
	// still established fresh, because a new process cannot prove it observed
	// the market between the previous shutdown and now.
	if recovered := m.countOpenSignals(ctx); recovered > 0 {
		session.recovered = true
		m.log.Info("recovering existing live session", "session", session.id, "open_trades", recovered)
	}

	m.persistSession(ctx, session, SessionStatusInitializing)

	m.initialSync(ctx)

	m.dispatch(ctx)

	m.mu.Lock()
	if session.readyAt == nil {
		now := time.Now().UTC()
		session.readyAt = &now
	}
	session.status = SessionStatusReady
	m.mu.Unlock()
	m.persistSession(ctx, session, SessionStatusReady)
	m.log.Info("forward-only engine ready",
		"session", session.id,
		"ready_at", session.readyAt,
		"signal_start_at", session.readyAt.Add(-m.cfg.SignalBoundarySkew),
		"recovered", session.recovered)
}

// countOpenSignals returns how many live signals are currently open across the
// configured streams. It is used only to classify a restart.
func (m *Manager) countOpenSignals(ctx context.Context) int {
	m.mu.RLock()
	cfg, hasConfig := m.liveCfg, m.hasConfig
	exchanges := append([]domain.Exchange(nil), m.exchanges...)
	pairs := append([]domain.TradingPair(nil), m.pairs...)
	m.mu.RUnlock()
	if !hasConfig {
		return 0
	}
	algoCfg := domain.LiveConfigToAlgo(cfg)
	if algoCfg.CTMAType == "" {
		algoCfg.CTMAType = "SMA"
	}
	hash := algorithm.ConfigFingerprint(algoCfg)
	count := 0
	for _, ex := range exchanges {
		if !ex.Enabled {
			continue
		}
		for _, pair := range pairs {
			if !pair.Enabled {
				continue
			}
			for _, tf := range cfg.Timeframes {
				if _, ok, err := m.store.FindOpenSignal(ctx, ex.Code, pair.Symbol, tf, hash); err == nil && ok {
					count++
				}
			}
		}
	}
	return count
}

// initialSync synchronizes every configured stream once, in parallel, so the
// session boundary is established from complete market data. Streams that fail
// or time out stay unready and are retried by the poll loop; they establish
// their own boundary when they first succeed.
func (m *Manager) initialSync(ctx context.Context) {
	tasks := m.configuredTasks()
	m.mu.Lock()
	m.syncTotal = len(tasks)
	m.mu.Unlock()
	if len(tasks) == 0 {
		return
	}

	syncCtx := ctx
	cancel := func() {}
	if m.cfg.InitialSyncTimeout > 0 {
		syncCtx, cancel = context.WithTimeout(ctx, m.cfg.InitialSyncTimeout)
	}
	defer cancel()

	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for _, task := range tasks {
		task := task
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-syncCtx.Done():
				m.markStreamFailed(task, syncCtx.Err())
				return
			}
			ss := m.stream(task)
			ss.runMu.Lock()
			defer ss.runMu.Unlock()
			if err := m.doRunStream(syncCtx, task, ss, true); err != nil {
				m.log.Warn("initial stream synchronization failed",
					"exchange", task.exchange, "symbol", task.symbol, "timeframe", task.timeframe, "error", err)
				m.publishError(task, ss, err)
				return
			}
			m.mu.Lock()
			m.syncDone++
			m.mu.Unlock()
		}()
	}
	wg.Wait()
}

// configuredTasks lists every stream the current configuration implies.
func (m *Manager) configuredTasks() []streamTask {
	m.mu.RLock()
	cfg, hasConfig := m.liveCfg, m.hasConfig
	exchanges := append([]domain.Exchange(nil), m.exchanges...)
	pairs := append([]domain.TradingPair(nil), m.pairs...)
	m.mu.RUnlock()
	if !hasConfig {
		return nil
	}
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
	return tasks
}

// warmupCandles is the number of confirmed candles used only to initialize
// indicator state. It always covers every rolling window with headroom.
func (m *Manager) warmupCandles(cfg domain.AlgoConfig) int {
	want := strategy.WarmupBars(cfg)
	if m.cfg.WarmupCandles > want {
		return m.cfg.WarmupCandles
	}
	return want
}

// initializeLocked builds a fresh engine, indicator set and forward-only
// boundary for one stream, then feeds historical candles through the
// indicators only. No signal is generated from that history: the engine is
// IDLE and gated by the boundary before the first warm-up candle is applied.
//
// Returns the number of warm-up candles applied.
func (m *Manager) initializeLocked(ss *streamRuntime, task streamTask, algoCfg domain.AlgoConfig,
	warmup []domain.Candle, now time.Time) int {
	sessionID, startedAt, recovered := m.sessionIdentity()

	engine := algorithm.New(algoCfg, task.exchange, task.symbol, task.timeframe)
	boundary := domain.NewSignalBoundary(sessionID, startedAt, now, task.timeframe, m.cfg.SignalBoundarySkew)
	engine.SetSignalBoundary(boundary)

	ss.engine = engine
	ss.inds = strategy.NewIndicatorSet(algoCfg)
	ss.initialized = true
	ss.cfgHash = algorithm.ConfigFingerprint(algoCfg)
	ss.exitSensitivity = algoCfg.ExitSensitivity
	ss.sessionID = sessionID
	ss.boundary = boundary
	ss.ready = true
	ss.phase = PhaseInitializing
	ss.warmupCount = 0
	ss.lastClosed = time.Time{}
	ss.lastCandle = nil
	ss.openCandle = nil
	ss.lastSnap = strategy.Snapshot{}
	ss.persisted = map[string]persistedSignal{}
	ss.pending = nil
	ss.recovered = false
	ss.recoveredSignal = ""
	ss.awaitingFirstCandle = true

	for _, c := range warmup {
		snap := ss.inds.Update(c)
		ss.lastSnap = snap
		ss.lastClosed = c.OpenTime
		cc := c
		ss.lastCandle = &cc
		ss.warmupCount++
	}

	// Seed the previous-candle context so the first eligible candle's crossings
	// are well defined, exactly as the backtester does.
	if ss.lastSnap.HARSI.Ready {
		engine.Seed(ss.lastSnap.HARSI.Close, ss.lastSnap.HARSI.Color, ss.lastSnap.HARSI.Close)
	}

	// Recover an active trade from a previous run. The trade is restored, not
	// regenerated: its extreme/entry timestamps stay as they were persisted and
	// no historical signal row is created by this process.
	if recovered {
		if open, ok, err := m.store.FindOpenSignal(context.Background(), task.exchange, task.symbol, task.timeframe, ss.cfgHash); err == nil && ok {
			if ss.lastClosed.IsZero() || !open.ExtremeTime.After(ss.lastClosed) {
				if engine.Restore(open) {
					ss.recovered = true
					ss.recoveredSignal = open.ID.String()
					m.log.Info("recovered active trade",
						"exchange", task.exchange, "symbol", task.symbol, "timeframe", task.timeframe,
						"signal", open.ID, "status", open.Status)
				}
			}
		}
	}

	// Recover developing setups. A setup is not a signal: it is detection in
	// progress, so restoring one never creates a row in Signal History and never
	// replays the events that produced it. It continues from the state and the
	// latched conditions it was persisted with.
	if recovered {
		if setups, err := m.store.DevelopingSetups(context.Background()); err == nil {
			for _, st := range setups {
				if st.Exchange != task.exchange || st.Symbol != task.symbol || st.Timeframe != task.timeframe {
					continue
				}
				if engine.RestoreSetup(st) {
					m.log.Info("recovered developing setup",
						"exchange", task.exchange, "symbol", task.symbol, "timeframe", task.timeframe,
						"setup", st.ID, "state", st.State)
				}
			}
		}
	}

	ss.phase = PhaseReady
	ss.updatedAt = now
	return ss.warmupCount
}

func (m *Manager) sessionIdentity() (string, time.Time, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.session == nil {
		m.session = &sessionState{id: uuid.NewString(), startedAt: time.Now().UTC(), status: SessionStatusInitializing}
	}
	return m.session.id, m.session.startedAt, m.session.recovered
}

func (m *Manager) markStreamFailed(task streamTask, err error) {
	ss := m.stream(task)
	ss.mu.Lock()
	if !ss.ready {
		ss.phase = PhaseFailed
		if err != nil {
			ss.errText = err.Error()
		}
		ss.updatedAt = time.Now().UTC()
	}
	ss.mu.Unlock()
}

// forwardOnlyInfo builds the per-snapshot forward-only descriptor.
func (m *Manager) forwardOnlyInfo(ss *streamRuntime) *ForwardOnlyInfo {
	status := ss.streamStatusLocked()
	return &ForwardOnlyInfo{
		SessionID:               status.SessionID,
		GenerationMode:          domain.GenerationModeForward,
		Ready:                   status.Ready,
		Phase:                   status.Phase,
		ReadyAt:                 status.ReadyAt,
		SignalFrom:              status.SignalFrom,
		FirstEligibleCandleOpen: status.FirstEligibleCandleOpen,
		WarmupCandles:           status.WarmupCandles,
		AwaitingFirstCandle:     status.AwaitingFirstCandle,
		RecoveredSignalID:       status.RecoveredSignalID,
	}
}

// EngineSession returns the running session and the per-stream forward-only
// startup state.
func (m *Manager) EngineSession() EngineSession {
	m.mu.RLock()
	var sess sessionState
	if m.session != nil {
		sess = *m.session
	}
	streams := make([]*streamRuntime, 0, len(m.streams))
	for _, ss := range m.streams {
		streams = append(streams, ss)
	}
	m.mu.RUnlock()

	out := EngineSession{
		SessionID: sess.id,
		StartedAt: sess.startedAt,
		ReadyAt:   sess.readyAt,
		Status:    sess.status,
		Mode:      domain.GenerationModeForward,
		Skew:      m.cfg.SignalBoundarySkew.String(),
		Warmup:    m.cfg.WarmupCandles,
		ServerNow: time.Now().UTC(),
		Recovered: sess.recovered,
		Streams:   make([]StreamStatus, 0, len(streams)),
	}
	if sess.readyAt != nil {
		start := sess.readyAt.Add(-m.cfg.SignalBoundarySkew).UTC()
		out.SignalFrom = &start
	}
	for _, ss := range streams {
		ss.mu.Lock()
		status := ss.streamStatusLocked()
		ss.mu.Unlock()
		if status.Exchange == "" {
			continue
		}
		if status.Ready {
			out.ReadyCount++
		}
		out.Streams = append(out.Streams, status)
	}
	sort.Slice(out.Streams, func(i, j int) bool {
		a, b := out.Streams[i], out.Streams[j]
		if a.Exchange != b.Exchange {
			return a.Exchange < b.Exchange
		}
		if a.Symbol != b.Symbol {
			return a.Symbol < b.Symbol
		}
		return a.Timeframe < b.Timeframe
	})
	out.Count = len(out.Streams)
	return out
}

func (ss *streamRuntime) streamStatusLocked() StreamStatus {
	status := StreamStatus{
		Exchange:            ss.snapshot.Exchange,
		Symbol:              ss.snapshot.Symbol,
		Timeframe:           ss.snapshot.Timeframe,
		Phase:               ss.phase,
		Ready:               ss.ready,
		SessionID:           ss.sessionID,
		WarmupCandles:       ss.warmupCount,
		RecoveredSignalID:   ss.recoveredSignal,
		AwaitingFirstCandle: ss.awaitingFirstCandle,
		Error:               ss.errText,
		UpdatedAt:           ss.updatedAt,
	}
	if status.Phase == "" {
		status.Phase = PhaseConnecting
	}
	if ss.ready {
		b := ss.boundary
		if !b.ReadyAt.IsZero() {
			readyAt := b.ReadyAt
			status.ReadyAt = &readyAt
		}
		if !b.SignalStart.IsZero() {
			start := b.SignalStart
			status.SignalFrom = &start
		}
		if !b.FirstEligibleCandleOpen.IsZero() {
			first := b.FirstEligibleCandleOpen
			status.FirstEligibleCandleOpen = &first
		}
	}
	if !ss.lastClosed.IsZero() {
		last := ss.lastClosed
		status.LastProcessedCandle = &last
	}
	return status
}

// persistSession writes the session row. Failures are logged, never fatal: the
// in-memory boundary is authoritative for this process.
func (m *Manager) persistSession(ctx context.Context, sess *sessionState, status string) {
	if sess == nil {
		return
	}
	var signalStart *time.Time
	if sess.readyAt != nil {
		t := sess.readyAt.Add(-m.cfg.SignalBoundarySkew).UTC()
		signalStart = &t
	}
	detail := map[string]any{
		"mode":           domain.GenerationModeForward,
		"boundarySkewMs": m.cfg.SignalBoundarySkew.Milliseconds(),
		"warmupCandles":  m.cfg.WarmupCandles,
		"recovered":      sess.recovered,
	}
	row := store.EngineSession{
		SessionID:   sess.id,
		StartedAt:   sess.startedAt,
		ReadyAt:     sess.readyAt,
		SignalStart: signalStart,
		Status:      status,
		StreamTotal: m.syncTotal,
		StreamReady: m.syncDone,
		ConfigHash:  sess.configHash,
		Version:     Version,
		Detail:      detail,
	}
	if err := m.store.CreateEngineSession(ctx, row); err != nil {
		m.log.Warn("persist engine session failed", "error", err, "session", sess.id)
	}
}

// recordStreamReady updates the session row once per stream transition so the
// persisted readiness matches what the API reports.
func (m *Manager) recordStreamReady() {
	m.mu.Lock()
	session := m.session
	m.mu.Unlock()
	if session == nil {
		return
	}
	m.persistSession(context.Background(), session, session.status)
}
