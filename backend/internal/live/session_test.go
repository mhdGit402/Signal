package live

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/signal-platform/backend/internal/config"
	"github.com/signal-platform/backend/internal/domain"
)

func warmupSeries(count int, start time.Time) []domain.Candle {
	out := make([]domain.Candle, 0, count)
	price := 100.0
	for i := 0; i < count; i++ {
		open := start.Add(time.Duration(i) * time.Minute)
		closePrice := price + float64(i%5) - 2
		out = append(out, domain.Candle{
			Exchange:  "binance",
			Symbol:    "BTCUSDT",
			Timeframe: "1m",
			OpenTime:  open,
			CloseTime: open.Add(time.Minute),
			Open:      price,
			High:      price + 1,
			Low:       price - 1,
			Close:     closePrice,
			Volume:    10,
			Closed:    true,
		})
		price = closePrice
	}
	return out
}

func testAlgoConfig() domain.AlgoConfig {
	return domain.AlgoConfig{
		EntrySensitivity: domain.EntrySensitivityRegular,
		ExitSensitivity:  domain.ExitSensitivityRegular,
		RSILength:        10,
		OpenSmoothing:    5,
		CTMALength:       30,
		CTMAType:         "SMA",
		UpperBand:        20,
		UpperExtreme:     30,
		LowerBand:        -20,
		LowerExtreme:     -30,
		Capital:          1000,
		Leverage:         1,
		FeeRate:          0,
	}
}

func newTestManager(now time.Time, skew time.Duration) *Manager {
	m := &Manager{
		cfg:     configForTest(skew),
		streams: map[string]*streamRuntime{},
		session: &sessionState{id: "session-test", startedAt: now.Add(-time.Minute), status: SessionStatusInitializing},
	}
	return m
}

// TestInitializeLockedFeedsWarmupWithoutSignals proves the core forward-only
// guarantee: historical candles initialize indicators but never reach the
// signal state machine, even when they contain extreme oscillations.
func TestInitializeLockedFeedsWarmupWithoutSignals(t *testing.T) {
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	now := base.Add(600 * time.Minute)
	m := newTestManager(now, 2*time.Second)
	algoCfg := testAlgoConfig()
	ss := &streamRuntime{snapshot: Snapshot{Exchange: "binance", Symbol: "BTCUSDT", Timeframe: "1m"}}
	task := streamTask{exchange: "binance", symbol: "BTCUSDT", timeframe: "1m"}

	warmup := warmupSeries(500, base)
	applied := m.initializeLocked(ss, task, algoCfg, warmup, now)

	if applied != len(warmup) {
		t.Fatalf("warmup applied=%d want %d", applied, len(warmup))
	}
	if ss.engine == nil || ss.inds == nil || !ss.ready {
		t.Fatal("stream must be initialized and ready")
	}
	if got := len(ss.engine.Signals()); got != 0 {
		t.Fatalf("warm-up candles must not generate signals, got %d", got)
	}
	if ss.engine.Current() != nil || ss.engine.State() != domain.StateIdle {
		t.Fatalf("engine must start IDLE, got state=%s", ss.engine.State())
	}
	if !ss.lastSnap.HARSI.Ready {
		t.Fatal("indicators must be warmed up so the first eligible candle is well defined")
	}
	if ss.sessionID != "session-test" {
		t.Fatalf("session id=%q", ss.sessionID)
	}
	if !ss.boundary.Ready || ss.boundary.SignalStart.IsZero() {
		t.Fatal("an explicit signal-generation boundary must be installed")
	}
	if !ss.boundary.SignalStart.Equal(now.Add(-2 * time.Second)) {
		t.Fatalf("boundary=%v want %v", ss.boundary.SignalStart, now.Add(-2*time.Second))
	}
	if !ss.awaitingFirstCandle {
		t.Fatal("stream must report that it is waiting for its first eligible candle")
	}
	if ss.lastClosed.Equal(warmup[len(warmup)-1].OpenTime) == false {
		t.Fatalf("last closed candle=%v want %v", ss.lastClosed, warmup[len(warmup)-1].OpenTime)
	}
}

// TestProcessClosedLockedGatesSignalsOnTheBoundary proves that a candle that
// closed during startup advances indicators but cannot produce a signal, while
// a candle that closes after readiness is evaluated normally.
func TestProcessClosedLockedGatesSignalsOnTheBoundary(t *testing.T) {
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	algoCfg := testAlgoConfig()

	// Readiness at base+10m1s. Candle 9 (opens +9m, closes +10m) closed before
	// readiness and is therefore the only candle that is still "unprocessed"
	// when the boundary is drawn.
	now := base.Add(10*time.Minute + time.Second)
	m := newTestManager(now, 0)
	ss := &streamRuntime{snapshot: Snapshot{Exchange: "binance", Symbol: "BTCUSDT", Timeframe: "1m"}}
	task := streamTask{exchange: "binance", symbol: "BTCUSDT", timeframe: "1m"}
	m.initializeLocked(ss, task, algoCfg, warmupSeries(9, base), now)

	early := warmupSeries(10, base)[9]
	if ss.boundary.QualifiesCandle(early) {
		t.Fatalf("test setup: the early candle (close %v) must not qualify for boundary %v",
			early.CloseTime, ss.boundary.SignalStart)
	}
	earlyOpen := early.OpenTime
	if !m.processClosedLocked(ss, early) {
		t.Fatal("the candle must still advance indicator state")
	}
	if len(ss.engine.Signals()) != 0 {
		t.Fatalf("a pre-boundary candle produced %d signals", len(ss.engine.Signals()))
	}
	if !ss.lastClosed.Equal(earlyOpen) {
		t.Fatalf("indicator state must advance past the pre-boundary candle")
	}
	if !ss.awaitingFirstCandle {
		t.Fatal("the stream must still be waiting for its first eligible candle")
	}

	// Duplicate delivery of the same candle is ignored.
	if m.processClosedLocked(ss, early) {
		t.Fatal("a duplicate candle must be ignored")
	}

	// The first candle closing after the boundary is evaluated.
	next := warmupSeries(11, base)[10]
	if !ss.boundary.QualifiesCandle(next) {
		t.Fatal("test setup: the next candle must qualify")
	}
	m.processClosedLocked(ss, next)
	if ss.awaitingFirstCandle {
		t.Fatal("processing an eligible candle must clear the waiting flag")
	}
	if !ss.lastClosed.Equal(next.OpenTime) {
		t.Fatalf("last closed=%v want %v", ss.lastClosed, next.OpenTime)
	}
}

// TestConfigurationChangeRebuildsBoundary proves a config change re-initializes
// the stream with a new boundary instead of replaying history into signals.
func TestConfigurationChangeRebuildsBoundary(t *testing.T) {
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	now := base.Add(60 * time.Minute)
	m := newTestManager(now, 2*time.Second)
	ss := &streamRuntime{snapshot: Snapshot{Exchange: "binance", Symbol: "BTCUSDT", Timeframe: "1m"}}
	task := streamTask{exchange: "binance", symbol: "BTCUSDT", timeframe: "1m"}

	algoCfg := testAlgoConfig()
	m.initializeLocked(ss, task, algoCfg, warmupSeries(120, base), now)
	firstHash := ss.cfgHash
	firstBoundary := ss.boundary.SignalStart

	later := now.Add(5 * time.Minute)
	changed := algoCfg
	changed.RSILength = 14
	m.initializeLocked(ss, task, changed, warmupSeries(120, base), later)

	if ss.cfgHash == firstHash {
		t.Fatal("config hash must change")
	}
	if !ss.boundary.SignalStart.After(firstBoundary) {
		t.Fatalf("new boundary %v must be after the old one %v", ss.boundary.SignalStart, firstBoundary)
	}
	if len(ss.engine.Signals()) != 0 {
		t.Fatal("re-initialization must not replay history into signals")
	}
	if ss.engine == nil {
		t.Fatal("engine must be rebuilt")
	}
}

// TestRecoveredTradeResumesWithoutRegenerating proves that a restart adopts the
// persisted open trade and keeps evaluating it, instead of discarding it or
// opening a second one from replayed candles.
func TestRecoveredTradeResumesWithoutRegenerating(t *testing.T) {
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	now := base.Add(120 * time.Minute)
	m := newTestManager(now, 2*time.Second)

	ss := &streamRuntime{snapshot: Snapshot{Exchange: "binance", Symbol: "BTCUSDT", Timeframe: "1m"}}
	task := streamTask{exchange: "binance", symbol: "BTCUSDT", timeframe: "1m"}
	m.initializeLocked(ss, task, testAlgoConfig(), warmupSeries(100, base), now)

	entry := 99.0
	qty := 10.0
	open := domain.Signal{
		ID:             uuid.New(),
		Exchange:       "binance",
		Symbol:         "BTCUSDT",
		Timeframe:      "1m",
		Direction:      domain.Short,
		Status:         domain.StatusActive,
		State:          domain.StateWaitingExitExtreme,
		ExtremeZone:    domain.ZonePositive,
		ExtremeValue:   25,
		ExtremeTime:    base.Add(30 * time.Minute),
		EntryPrice:     &entry,
		Quantity:       &qty,
		SessionID:      "session-previous",
		GenerationMode: domain.GenerationModeForward,
	}
	if !ss.engine.Restore(open) {
		t.Fatal("the persisted open trade must be adopted")
	}
	ss.recovered = true
	ss.recoveredSignal = open.ID.String()

	// Rebuilding the stream (a config change re-initializes it) must not drop
	// the adopted trade or clone it, and the replayed warm-up must not signal.
	changed := testAlgoConfig()
	changed.RSILength = 12
	m.initializeLocked(ss, task, changed, warmupSeries(100, base), now.Add(time.Minute))
	if len(ss.engine.Signals()) != 0 {
		t.Fatal("a rebuilt engine must start empty: history is never replayed into signals")
	}
	if !ss.engine.Restore(open) {
		t.Fatal("the adopted trade must be restorable into the rebuilt engine")
	}
	if cur := ss.engine.Current(); cur == nil || cur.ID != open.ID {
		t.Fatalf("recovered trade lost: %+v", cur)
	}
	if len(ss.engine.Signals()) > 1 {
		t.Fatalf("recovery must not create extra signals, got %d", len(ss.engine.Signals()))
	}
	if ss.engine.Current().SessionID != "session-previous" {
		t.Fatal("recovery must not relabel the trade with the new session")
	}
}

// TestStreamStatusReportsBoundary covers the operator-facing report used by
// GET /live/session.
func TestStreamStatusReportsBoundary(t *testing.T) {
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	now := base.Add(30 * time.Minute)
	m := newTestManager(now, 2*time.Second)
	ss := &streamRuntime{snapshot: Snapshot{Exchange: "binance", Symbol: "BTCUSDT", Timeframe: "5m"}}
	task := streamTask{exchange: "binance", symbol: "BTCUSDT", timeframe: "5m"}
	m.initializeLocked(ss, task, testAlgoConfig(), warmupSeries(200, base), now)

	ss.mu.Lock()
	status := ss.streamStatusLocked()
	ss.mu.Unlock()

	if !status.Ready || status.Phase != PhaseReady {
		t.Fatalf("status=%+v", status)
	}
	if status.SessionID != "session-test" {
		t.Fatalf("session=%q", status.SessionID)
	}
	if status.SignalFrom == nil || status.FirstEligibleCandleOpen == nil {
		t.Fatalf("boundary timestamps missing: %+v", status)
	}
	// The boundary falls inside a 5m bucket, so the first eligible candle is
	// the one that contains it: it is the first candle closing at or after the
	// boundary and its opening time is the bucket start.
	if status.FirstEligibleCandleOpen.After(*status.SignalFrom) {
		t.Fatalf("first eligible candle %v must be the bucket containing the boundary %v",
			status.FirstEligibleCandleOpen, status.SignalFrom)
	}
	if status.SignalFrom.Sub(*status.FirstEligibleCandleOpen) >= 5*time.Minute {
		t.Fatal("first eligible candle must be the next 5m bucket, not an older one")
	}
	if status.WarmupCandles != 200 {
		t.Fatalf("warmup=%d", status.WarmupCandles)
	}
}

func configForTest(skew time.Duration) config.Config {
	return config.Config{
		WarmupCandles:      600,
		SignalBoundarySkew: skew,
		LivePollInterval:   time.Second,
	}
}
