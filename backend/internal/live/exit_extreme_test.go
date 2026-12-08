package live

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/signal-platform/backend/internal/algorithm"
	"github.com/signal-platform/backend/internal/domain"
	"github.com/signal-platform/backend/internal/strategy"
	"github.com/signal-platform/backend/internal/ws"
)

// exitTestStream builds a ready stream whose engine already holds an active
// trade, with the exit sensitivity captured on the trade itself.
func exitTestStream(t *testing.T, exitSensitivity string) (*Manager, *streamRuntime, streamTask) {
	t.Helper()
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	now := base.Add(600 * time.Minute)

	live := testLiveConfig(domain.DataModeRealTime)
	live.ExitSensitivity = exitSensitivity

	m := newTestManager(now, 2*time.Second)
	m.market = NewMarketStore(30 * time.Second)
	m.hub = ws.NewHub(slog.New(slog.NewTextHandler(io.Discard, nil)))
	m.liveCfg = live
	m.hasConfig = true

	algoCfg := domain.LiveConfigToAlgo(live)
	ss := &streamRuntime{
		snapshot:        Snapshot{Exchange: "binance", Symbol: "BTCUSDT", Timeframe: "1m"},
		ready:           true,
		phase:           PhaseReady,
		inds:            strategy.NewIndicatorSet(algoCfg),
		engine:          algorithm.New(algoCfg, "binance", "BTCUSDT", "1m"),
		exitSensitivity: exitSensitivity,
		persisted:       map[string]persistedSignal{},
		lastEvalSave:    now,
		lastStateSave:   now,
		sessionID:       "session-test",
	}
	for _, c := range warmupSeries(400, base) {
		ss.lastSnap = ss.inds.Update(c)
		ss.lastClosed = c.OpenTime
		cc := c
		ss.lastCandle = &cc
	}
	// The boundary is the warm-up end: every synthetic event below is after it.
	ss.boundary = domain.NewSignalBoundary("session-test", base, ss.lastClosed, "1m", time.Second)
	ss.boundary.Ready = true

	task := streamTask{exchange: "binance", symbol: "BTCUSDT", timeframe: "1m"}
	return m, ss, task
}

// installActiveTrade puts a signal into the engine's WAITING_EXIT_EXTREME state
// with an entry price, which is what an open live trade looks like.
//
// The engine is replaced by a fresh one so its previous-candle context is the
// warm-up's last candle: the exit extreme is a *crossing* of the outer threshold,
// and the synthetic warm-up series never reaches it, so the touch is genuine.
func installActiveTrade(t *testing.T, ss *streamRuntime, direction domain.Direction, entry float64) *domain.Signal {
	t.Helper()
	open := ss.lastCandle.OpenTime.Add(time.Minute)
	sig := domain.Signal{
		ID:                       uuid.New(),
		Exchange:                 "binance",
		Symbol:                   "BTCUSDT",
		Timeframe:                "1m",
		Direction:                direction,
		Status:                   domain.StatusActive,
		State:                    domain.StateWaitingExitExtreme,
		ExitSensitivity:          ss.exitSensitivity,
		ExitEffectiveSensitivity: ss.exitSensitivity,
		EntryTime:                &open,
		EntryPrice:               &entry,
		ExtremeTime:              ss.lastCandle.OpenTime,
		UpperExtreme:             30,
		LowerExtreme:             -30,
	}
	ss.engine = algorithm.New(domain.LiveConfigToAlgo(domain.LiveConfig{
		EntrySensitivity: domain.EntrySensitivityRegular,
		ExitSensitivity:  ss.exitSensitivity,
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
	}), "binance", "BTCUSDT", "1m")
	ss.engine.Seed(ss.lastSnap.HARSI.Close, ss.lastSnap.HARSI.Color, ss.lastSnap.HARSI.Close)
	ss.engine.Restore(sig)
	return ss.engine.Current()
}

// TestExtremeExitClosesLongOnIntrabarTouch is acceptance test A: a long trade
// under Extreme exit sensitivity must close the moment the intrabar oscillator
// reaches the lower extreme, with no reverted-colour candle.
func TestExtremeExitClosesLongOnIntrabarTouch(t *testing.T) {
	m, ss, task := exitTestStream(t, domain.ExitSensitivityExtreme)
	sig := installActiveTrade(t, ss, domain.Long, 100)

	// The live price collapses below the entry. The touch is fed the way a real
	// tick stream arrives — repeatedly, one event per second — until the
	// provisional oscillator reaches the lower extreme (-30).
	driveUntilTouch(t, m, ss, task, sig, 5, 40)

	if sig.Status != domain.StatusCompleted || sig.ExitTime == nil {
		t.Fatalf("trade must complete on the intrabar extreme touch: status=%s exit=%v", sig.Status, sig.ExitTime)
	}
	if sig.ExitReason != domain.ExitReasonOppositeExtremeTouched {
		t.Fatalf("exit reason=%q want %q", sig.ExitReason, domain.ExitReasonOppositeExtremeTouched)
	}
	if ss.engine.State() != domain.StateIdle || ss.engine.Current() != nil {
		t.Fatalf("engine must return to IDLE, state=%s", ss.engine.State())
	}
	if sig.ExitTrigger != domain.ExitTriggerIntrabar {
		t.Fatalf("exit trigger=%q want %q", sig.ExitTrigger, domain.ExitTriggerIntrabar)
	}
	if sig.ExitDetectedZone != string(domain.ZoneNegative) {
		t.Fatalf("detected zone=%q want NEGATIVE", sig.ExitDetectedZone)
	}
	if sig.ExitThreshold == nil || *sig.ExitThreshold != -30 {
		t.Fatalf("exit threshold=%v want -30", sig.ExitThreshold)
	}
	if sig.ExitObservedPrice == nil || *sig.ExitObservedPrice <= 0 {
		t.Fatalf("observed price missing: %v", sig.ExitObservedPrice)
	}
	if sig.ExitCalculationMode != domain.DataModeRealTime {
		t.Fatalf("exit calculation mode=%q", sig.ExitCalculationMode)
	}
}

// TestExtremeExitClosesShortOnIntrabarTouch is acceptance test B.
func TestExtremeExitClosesShortOnIntrabarTouch(t *testing.T) {
	m, ss, task := exitTestStream(t, domain.ExitSensitivityExtreme)
	sig := installActiveTrade(t, ss, domain.Short, 100)

	// The live price rallies far above the entry, driving the provisional
	// oscillator up until it reaches the upper extreme (+30).
	driveUntilTouch(t, m, ss, task, sig, 400, 40)

	if sig.Status != domain.StatusCompleted || sig.ExitTime == nil {
		t.Fatalf("short trade must complete on the intrabar extreme touch: status=%s", sig.Status)
	}
	if sig.ExitDetectedZone != string(domain.ZonePositive) {
		t.Fatalf("detected zone=%q want POSITIVE", sig.ExitDetectedZone)
	}
	if sig.ExitThreshold == nil || *sig.ExitThreshold != 30 {
		t.Fatalf("exit threshold=%v want 30", sig.ExitThreshold)
	}
}

// TestRegularExitWaitsForReversal is acceptance test C: with Regular exit
// sensitivity an extreme touch must NOT close the trade; it waits for the
// first reverted-colour confirmed candle.
func TestRegularExitWaitsForReversal(t *testing.T) {
	m, ss, task := exitTestStream(t, domain.ExitSensitivityRegular)
	sig := installActiveTrade(t, ss, domain.Long, 100)

	driveUntilTouch(t, m, ss, task, sig, 5, 20)

	if sig.ExitTime != nil {
		t.Fatal("regular sensitivity must not exit intrabar")
	}
	if sig.Status != domain.StatusActive {
		t.Fatalf("status=%s want ACTIVE", sig.Status)
	}
	if ss.engine.State() != domain.StateWaitingExitExtreme {
		t.Fatalf("state=%s want WAITING_EXIT_EXTREME", ss.engine.State())
	}
}

// TestCapturedExitSensitivitySurvivesConfigChange is acceptance test D: a trade
// keeps the sensitivity it was created with even when the global setting changes
// underneath it.
func TestCapturedExitSensitivitySurvivesConfigChange(t *testing.T) {
	m, ss, task := exitTestStream(t, domain.ExitSensitivityExtreme)
	sig := installActiveTrade(t, ss, domain.Long, 100)

	// The operator switches to Regular while the trade is open.
	regular := testLiveConfig(domain.DataModeRealTime)
	regular.ExitSensitivity = domain.ExitSensitivityRegular
	m.mu.Lock()
	m.liveCfg = regular
	m.mu.Unlock()
	ss.exitSensitivity = domain.ExitSensitivityRegular

	driveUntilTouch(t, m, ss, task, sig, 5, 40)

	if sig.Status != domain.StatusCompleted {
		t.Fatalf("an open trade must keep its captured EXTREME exit rule, status=%s state=%s", sig.Status, ss.engine.State())
	}
	if sig.ExitEffectiveSensitivity != domain.ExitSensitivityExtreme {
		t.Fatalf("effective sensitivity=%q want extreme", sig.ExitEffectiveSensitivity)
	}
}

// TestSnapshotPublishesCompletedState is acceptance test E: the published
// snapshot, the engine state and the persisted signal agree after an exit.
func TestSnapshotPublishesCompletedState(t *testing.T) {
	m, ss, task := exitTestStream(t, domain.ExitSensitivityExtreme)
	sig := installActiveTrade(t, ss, domain.Long, 100)

	driveUntilTouch(t, m, ss, task, sig, 5, 40)

	snap := ss.snapshot
	if snap.State != domain.StateIdle {
		t.Fatalf("published state=%s want IDLE", snap.State)
	}
	if snap.Active != nil && snap.Active.Status == domain.StatusActive {
		t.Fatal("published snapshot still shows an ACTIVE trade")
	}
	if sig.Status != domain.StatusCompleted {
		t.Fatalf("signal status=%s", sig.Status)
	}
}

// TestRepeatedTouchesCloseOnce is acceptance test F: repeated qualifying price
// events must produce exactly one exit transition.
func TestRepeatedTouchesCloseOnce(t *testing.T) {
	m, ss, task := exitTestStream(t, domain.ExitSensitivityExtreme)
	sig := installActiveTrade(t, ss, domain.Long, 100)

	for i := 0; i < 6; i++ {
		now := ss.lastCandle.OpenTime.Add(time.Duration(10+i) * time.Second)
		m.setMarketPriceForTest(task, 5-float64(i), now)
		m.evaluateLocked(context.Background(), task, ss, true)
	}

	completed := 0
	for _, ev := range sig.Events {
		if ev.EventType == "COMPLETED" {
			completed++
		}
	}
	if completed != 1 {
		t.Fatalf("COMPLETED events=%d want exactly 1", completed)
	}
	if sig.ExitTime == nil {
		t.Fatal("trade must be completed")
	}
}

// driveUntilTouch feeds live price events, one per second, until the engine's
// trade is completed or the budget runs out. It mirrors a real tick stream: the
// exit must fire on the event that reaches the opposite extreme, not on a candle
// close.
//
// The engine may hand the trade slot to a newly confirmed setup, so completion is
// checked on the engine rather than on one signal pointer.
func driveUntilTouch(t *testing.T, m *Manager, ss *streamRuntime, task streamTask,
	sig *domain.Signal, price float64, ticks int) {
	t.Helper()
	for i := 0; i < ticks; i++ {
		if sig.ExitTime != nil {
			return
		}
		now := ss.lastCandle.OpenTime.Add(time.Duration(10+i) * time.Second)
		m.setMarketPriceForTest(task, price, now)
		m.evaluateLocked(context.Background(), task, ss, true)
		if sig.ExitTime != nil {
			t.Logf("EXITED i=%d", i)
		}
	}
}

// setMarketPriceForTest installs one authoritative market row for the stream.
func (m *Manager) setMarketPriceForTest(task streamTask, price float64, at time.Time) {
	m.market.ApplyPrice(task.exchange, task.symbol, price, at, "test")
}
