package algorithm

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/signal-platform/backend/internal/domain"
)

// gatedEngine builds an engine whose signal-generation boundary sits at the
// close of candle index `afterCandle`: warm-up candles are processed but may
// never open a setup.
func gatedEngine(t *testing.T, cfg domain.AlgoConfig, readyAt time.Time, session string) *Engine {
	t.Helper()
	engine := New(cfg, "binance", "BTCUSDT", "1m")
	boundary := domain.NewSignalBoundary(session, readyAt.Add(-time.Hour), readyAt, "1m", domain.DefaultSignalBoundarySkew)
	engine.SetSignalBoundary(boundary)
	return engine
}

func TestBoundaryBlocksSetupFromCandleThatClosedBeforeReadiness(t *testing.T) {
	// Candle 0 closes at testBase+1m. The engine becomes ready 30s after that,
	// so the setup candle was already complete during startup.
	readyAt := testBase.Add(90 * time.Second)
	engine := gatedEngine(t, testConfig(domain.EntrySensitivityRegular), readyAt, "session-1")
	engine.Seed(10, "red", 100)

	c0 := testCandle(0, 100, 100)
	engine.Process(testInput(0, c0, 25, "green", "red", 101, 100))

	if engine.Current() != nil {
		t.Fatalf("a candle closed before the boundary must not open a setup: %+v", engine.Current())
	}
	if len(engine.Signals()) != 0 {
		t.Fatalf("no signal may be generated before the boundary, got %d", len(engine.Signals()))
	}
	if engine.State() != domain.StateIdle {
		t.Fatalf("state=%s want IDLE", engine.State())
	}
}

func TestBoundaryAllowsSetupFromFirstCandleClosingAfterReadiness(t *testing.T) {
	// Ready at testBase+30s: candle 0 (closes +1m) qualifies, and it is the
	// first complete candle whose opening time is at or after the boundary.
	readyAt := testBase.Add(30 * time.Second)
	engine := gatedEngine(t, testConfig(domain.EntrySensitivityRegular), readyAt, "session-1")
	engine.Seed(10, "red", 100)

	c0 := testCandle(0, 100, 100)
	engine.Process(testInput(0, c0, 25, "green", "red", 101, 100))
	sig := engine.Current()
	if sig == nil {
		t.Fatal("a candle that closes after the boundary must be evaluated")
	}
	if sig.SessionID != "session-1" || sig.GenerationMode != domain.GenerationModeForward {
		t.Fatalf("signal provenance session=%q mode=%q", sig.SessionID, sig.GenerationMode)
	}
	if sig.SourceEventTime == nil || !sig.SourceEventTime.Equal(c0.CloseTime) {
		t.Fatalf("source event time=%v want %v", sig.SourceEventTime, c0.CloseTime)
	}
	if sig.GeneratedAt == nil || sig.GeneratedAt.Before(readyAt.Add(-time.Second)) {
		t.Fatalf("generatedAt=%v must be stamped at generation time", sig.GeneratedAt)
	}
}

func TestBoundarySkewAbsorbsExchangeClockSkewOnly(t *testing.T) {
	// Readiness at +61s and a 2s skew: a candle closing at +60s qualifies,
	// one closing at +59s does not.
	cfg := testConfig(domain.EntrySensitivityRegular)

	engine := gatedEngine(t, cfg, testBase.Add(61*time.Second), "s")
	engine.Seed(10, "red", 100)
	c := testCandle(0, 100, 100) // closes at +60s
	engine.Process(testInput(0, c, 25, "green", "red", 101, 100))
	if engine.Current() == nil {
		t.Fatal("a candle closing within the skew allowance must qualify")
	}

	engine = gatedEngine(t, cfg, testBase.Add(63*time.Second), "s")
	engine.Seed(10, "red", 100)
	engine.Process(testInput(0, c, 25, "green", "red", 101, 100))
	if engine.Current() != nil {
		t.Fatal("a candle closing earlier than the skew allowance must not qualify")
	}
}

func TestBoundaryUngatedEngineKeepsBacktestSemantics(t *testing.T) {
	engine := New(testConfig(domain.EntrySensitivityRegular), "binance", "BTCUSDT", "1m")
	engine.Seed(10, "red", 100)
	engine.Process(testInput(0, testCandle(0, 100, 100), 25, "green", "red", 101, 100))
	if engine.Current() == nil {
		t.Fatal("an engine without a boundary must behave exactly like the backtest replay")
	}
	if engine.Current().SessionID != "" || engine.Current().GenerationMode != "" {
		t.Fatal("an ungated engine must not claim forward-only provenance")
	}
}

func TestExitAtPriceRejectsReplayedEventsBeforeBoundary(t *testing.T) {
	readyAt := testBase.Add(30 * time.Second)
	engine := gatedEngine(t, testConfigWithExit(domain.EntrySensitivityRegular, domain.ExitSensitivityExtreme), readyAt, "s")
	engine.Seed(10, "red", 100)
	engine.Process(testInput(0, testCandle(0, 100, 100), 25, "green", "red", 101, 100))
	engine.Process(testInput(1, testCandle(1, 100, 99), 24, "red", "red", 101, 99))
	sig := engine.Current()
	if sig == nil || sig.Status != domain.StatusActive {
		t.Fatalf("expected an active trade, got %+v", sig)
	}
	candle := testCandle(2, 99, 98)
	in := testInput(2, candle, -31, "red", "red", 101, 98)

	if engine.ExitAtPrice(in, 98, testBase.Add(10*time.Second), "EXIT_EXTREME") {
		t.Fatal("a live event stamped before the boundary must never close a trade")
	}
	if sig.ExitTime != nil {
		t.Fatal("trade must remain open after a rejected replayed event")
	}
	if !engine.ExitAtPrice(in, 98, readyAt.Add(time.Minute), "EXIT_EXTREME") {
		t.Fatal("a live event after the boundary must close the trade")
	}
	if engine.ExitAtPrice(in, 98, readyAt.Add(2*time.Minute), "EXIT_EXTREME") {
		t.Fatal("exit must be applied exactly once")
	}
}

func TestRestoreAdoptsPersistedActiveTrade(t *testing.T) {
	readyAt := testBase.Add(30 * time.Second)
	engine := gatedEngine(t, testConfig(domain.EntrySensitivityRegular), readyAt, "session-2")
	engine.Seed(10, "red", 100)

	entry := 99.0
	qty := 10.0
	id := uuid.New()
	persisted := domain.Signal{
		ID:             id,
		Exchange:       "binance",
		Symbol:         "BTCUSDT",
		Timeframe:      "1m",
		Direction:      domain.Short,
		Status:         domain.StatusActive,
		State:          domain.StateWaitingExitExtreme,
		ExtremeZone:    domain.ZonePositive,
		ExtremeValue:   25,
		ExtremeTime:    testBase.Add(-30 * time.Minute),
		EntryPrice:     &entry,
		Quantity:       &qty,
		SessionID:      "session-1",
		GenerationMode: domain.GenerationModeForward,
	}
	if !engine.Restore(persisted) {
		t.Fatal("an active trade must be restorable")
	}
	cur := engine.Current()
	if cur == nil || cur.ID != id || cur.EntryPrice == nil || *cur.EntryPrice != entry {
		t.Fatalf("restored trade=%+v", cur)
	}
	if engine.State() != domain.StateWaitingExitExtreme {
		t.Fatalf("state=%s want WAITING_EXIT_EXTREME", engine.State())
	}
	if cur.GenerationMode != domain.GenerationModeForward {
		t.Fatalf("restored trade lost its generation mode: %q", cur.GenerationMode)
	}

	// A completed trade is not restorable.
	completed := persisted
	completed.Status = domain.StatusCompleted
	completed.ExitTime = &testBase
	if New(testConfig(domain.EntrySensitivityRegular), "binance", "BTCUSDT", "1m").Restore(completed) {
		t.Fatal("a completed trade must not be restored as active")
	}
}

func TestSignalBoundaryDerivesFirstEligibleCandle(t *testing.T) {
	readyAt := time.Date(2025, 1, 1, 0, 7, 30, 0, time.UTC)
	b := domain.NewSignalBoundary("s", readyAt.Add(-time.Minute), readyAt, "5m", 2*time.Second)
	if !b.Ready {
		t.Fatal("boundary must report readiness")
	}
	want := time.Date(2025, 1, 1, 0, 5, 0, 0, time.UTC)
	if !b.FirstEligibleCandleOpen.Equal(want) {
		t.Fatalf("first eligible candle open=%v want %v", b.FirstEligibleCandleOpen, want)
	}

	closedBefore := domain.Candle{Timeframe: "5m", OpenTime: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
		CloseTime: time.Date(2025, 1, 1, 0, 5, 0, 0, time.UTC), Closed: true}
	if b.QualifiesCandle(closedBefore) {
		t.Fatal("a candle closed before the boundary must not qualify")
	}
	inProgress := domain.Candle{Timeframe: "5m", OpenTime: time.Date(2025, 1, 1, 0, 5, 0, 0, time.UTC),
		CloseTime: time.Date(2025, 1, 1, 0, 10, 0, 0, time.UTC), Closed: true}
	if !b.QualifiesCandle(inProgress) {
		t.Fatal("the first candle closing after the boundary must qualify")
	}
	if b.QualifiesLiveEvent(time.Date(2025, 1, 1, 0, 7, 0, 0, time.UTC)) {
		t.Fatal("a live event before the boundary must not qualify")
	}
	if !b.QualifiesLiveEvent(time.Date(2025, 1, 1, 0, 7, 31, 0, time.UTC)) {
		t.Fatal("a live event after the boundary must qualify")
	}
}
