package algorithm

import (
	"testing"

	"github.com/signal-platform/backend/internal/domain"
)

// testConfig returns the strategy configuration the scenario tests run with.
// Entry/exit bands and extremes match the live defaults (20/30, -20/-30).
func setupTestConfig() domain.AlgoConfig {
	return testConfig(domain.EntrySensitivityRegular)
}

// setupEngine returns an engine seeded with a bearish colour, so a bullish
// reversal is well defined on the first event.
func setupEngine() *Engine {
	e := New(setupTestConfig(), "binance", "BTCUSDT", "1m")
	e.Seed(10, "red", 100)
	return e
}

// openLong runs the same two events the exit tests use to open a LONG trade.
func openLong(t *testing.T) (*Engine, *domain.Signal) {
	t.Helper()
	e := setupEngine()
	e.Process(testInput(0, testCandle(0, 100, 100), -25, "red", "green", 100, 100))
	e.Process(testInput(1, testCandle(1, 100, 101), -10, "green", "green", 100, 101))
	sig := e.Current()
	if sig == nil || sig.EntryTime == nil || sig.Status != domain.StatusActive || sig.Direction != domain.Long {
		t.Fatalf("expected an active LONG trade, got %+v", sig)
	}
	return e, sig
}

// openShort runs the same two events the exit tests use to open a SHORT trade.
func openShort(t *testing.T) (*Engine, *domain.Signal) {
	t.Helper()
	e := setupEngine()
	e.Process(testInput(0, testCandle(0, 100, 100), 25, "green", "red", 101, 100))
	e.Process(testInput(1, testCandle(1, 100, 99), 24, "red", "red", 101, 99))
	sig := e.Current()
	if sig == nil || sig.EntryTime == nil || sig.Status != domain.StatusActive || sig.Direction != domain.Short {
		t.Fatalf("expected an active SHORT trade, got %+v", sig)
	}
	return e, sig
}

// TestSetupFormsWhileTradeActive is scenario A: an open LONG trade must not stop
// a SHORT setup from being detected.
func TestSetupFormsWhileTradeActive(t *testing.T) {
	e, _ := openLong(t)

	// The market turns: the oscillator crosses into the negative band (from -10,
	// above the band) and the colour turns bearish. The long trade is still open
	// and has not exited.
	e.Process(testInput(2, testCandle(2, 101, 100), -25, "red", "red", 101, 100))

	// The opposite direction must be detected while the long trade is open.
	// The SHORT setup of the opening trade is still recorded, and the new SHORT
	// detection is its own setup: it is the most recent one.
	var shortSetup *domain.Setup
	for _, st := range e.AllSetups() {
		if st.Direction == domain.Short {
			shortSetup = st
		}
	}
	if shortSetup == nil {
		t.Fatal("an open trade must not block an opposite-direction setup")
	}
	if shortSetup.ExtremeTime == nil {
		t.Fatal("the new setup must latch its own extreme")
	}
	// The open LONG trade is never displaced by the new detection.
	if cur := e.Current(); cur == nil || cur.Direction != domain.Long || cur.Status != domain.StatusActive {
		t.Fatalf("the active LONG trade must stay active, got %+v", cur)
	}
}

// TestSetupConditionsConfirmInOneCandle is scenario B: every entry condition
// that becomes true on the same candle must confirm the setup on that candle.
// A chain of else-if branches would stop after the first condition.
func TestSetupConditionsConfirmInOneCandle(t *testing.T) {
	e := setupEngine()
	// The extreme is latched while the colour is still bullish: the oscillator
	// crosses from above the band into it.
	e.Process(testInput(0, testCandle(0, 100, 101), -22, "green", "red", 100, 101))

	// One candle later: the colour has reversed, CT volume is red and the price is
	// below the EMA. Every remaining condition must be consumed on this candle.
	e.Process(testInput(1, testCandle(1, 101, 99), -23, "red", "red", 101, 99))

	// The extreme and the reversal are latched on this candle.
	var st *domain.Setup
	for _, s := range e.AllSetups() {
		if s.Direction == domain.Short {
			st = s
		}
	}
	if st == nil {
		t.Fatal("expected a SHORT setup to be created")
	}
	if st.ExtremeTime == nil || st.ReversalTime == nil {
		t.Fatalf("extreme and reversal must both be latched on the same candle: %+v", st)
	}

	if st.State != domain.SetupEntryConfirmed {
		t.Fatalf("every condition became true on one candle; state=%s want ENTRY_CONFIRMED", st.State)
	}
	if st.SignalID == nil {
		t.Fatalf("a confirmed setup must produce exactly one signal, state=%s", st.State)
	}
	if st.EMATime == nil || st.ReversalTime == nil || st.ExtremeTime == nil {
		t.Fatalf("a confirmed setup must keep all three latched timestamps: %+v", st)
	}
}

// TestRepeatedEventsCreateOneSetup is scenario C: replaying the same candle must
// not create duplicate setups.
func TestRepeatedEventsCreateOneSetup(t *testing.T) {
	e := setupEngine()
	in := testInput(0, testCandle(0, 100, 101), 5, "green", "green", 100, 101)
	e.Process(in)
	for i := 0; i < 5; i++ {
		e.Process(in)
	}
	if got := len(e.AllSetups()); got > 1 {
		t.Fatalf("repeated events created %d setups, want at most 1", got)
	}
}

// TestSetupConfirmsOnlyOnce is scenario D: a setup produces at most one signal,
// even when further events keep every condition true.
func TestSetupConfirmsOnlyOnce(t *testing.T) {
	e := setupEngine()
	e.Process(testInput(0, testCandle(0, 100, 101), 5, "green", "green", 100, 101))
	e.Process(testInput(1, testCandle(1, 101, 99), -25, "red", "red", 101, 99))
	for i := 2; i < 8; i++ {
		e.Process(testInput(i, testCandle(i, 99, 98), -26, "red", "red", 101, 97))
	}
	confirmed := 0
	for _, st := range e.AllSetups() {
		if st.SignalID != nil {
			confirmed++
		}
	}
	if confirmed > 1 {
		t.Fatalf("%d setups produced signals, want at most 1 per setup", confirmed)
	}
}

// TestSetupRestoreContinuesNotRestarts is scenario E: a restored setup continues
// from its latched state and never replays the events that produced it.
func TestSetupRestoreContinuesNotRestarts(t *testing.T) {
	e := setupEngine()
	e.Process(testInput(0, testCandle(0, 100, 101), 5, "green", "green", 100, 101))
	e.Process(testInput(1, testCandle(1, 101, 99), -23, "red", "red", 101, 99))

	var src *domain.Setup
	for _, st := range e.Setups() {
		if st.Direction == domain.Short && st.State == domain.SetupWaitingForColorReversal {
			src = st
		}
	}
	if src == nil {
		t.Fatal("expected a developing SHORT setup")
	}
	if src.SignalID != nil {
		t.Fatal("the developing setup must not have produced a signal yet")
	}

	restored := setupEngine()
	if !restored.RestoreSetup(*src) {
		t.Fatal("a developing setup must be restorable")
	}
	if got := len(restored.Signals()); got != 0 {
		t.Fatalf("restoring a setup must not create signals: %d, want 0", got)
	}
	if len(restored.Setups()) != 1 {
		t.Fatalf("restored setups=%d want 1", len(restored.Setups()))
	}
	got := restored.Setups()[0]
	if got.State != src.State || got.ExtremeTime == nil {
		t.Fatalf("restored setup lost its latched conditions: %+v", got)
	}
}

// TestLongSetupFormsWhileShortTradeActive is the mirror of scenario A: a SHORT
// trade must not block a LONG setup.
func TestLongSetupFormsWhileShortTradeActive(t *testing.T) {
	e, _ := openShort(t)

	// The oscillator crosses from below the upper band into it while the colour
	// turns bullish. The short trade is still open.
	e.Process(testInput(2, testCandle(2, 99, 101), 22, "green", "green", 99, 101))
	var longSetup *domain.Setup
	for _, st := range e.AllSetups() {
		if st.Direction == domain.Long {
			longSetup = st
		}
	}
	if longSetup == nil {
		t.Fatalf("an open SHORT trade must not block a LONG setup, setups=%+v", e.AllSetups())
	}
}

// TestSetupSignalLinksToItsSetup is scenario F: the confirmed signal carries the
// setup that produced it, and the setup carries the signal, so a trade can always
// be traced back to the conditions that detected it.
func TestSetupSignalLinksToItsSetup(t *testing.T) {
	e := setupEngine()
	e.Process(testInput(0, testCandle(0, 100, 101), -22, "green", "red", 100, 101))
	e.Process(testInput(1, testCandle(1, 101, 99), -23, "red", "red", 101, 99))

	var st *domain.Setup
	for _, s := range e.AllSetups() {
		if s.Direction == domain.Short {
			st = s
		}
	}
	if st == nil || st.SignalID == nil {
		t.Fatalf("expected a confirmed SHORT setup, got %+v", st)
	}
	var sig *domain.Signal
	for _, s := range e.Signals() {
		if s.ID == *st.SignalID {
			sig = s
		}
	}
	if sig == nil {
		t.Fatalf("the setup points at a signal that does not exist: %v", *st.SignalID)
	}
	if sig.SetupID == nil || *sig.SetupID != st.ID {
		t.Fatalf("signal setup link=%v want %v", sig.SetupID, st.ID)
	}
	if sig.Direction != domain.Short {
		t.Fatalf("signal direction=%s want SHORT", sig.Direction)
	}
}

// TestSetupConfirmedWhileTradeActiveIsRecorded is scenario G: a setup confirmed
// while another trade is open still produces its signal, flagged as such, and the
// open trade keeps running.
func TestSetupConfirmedWhileTradeActiveIsRecorded(t *testing.T) {
	e, longSig := openLong(t)
	before := len(e.Signals())

	// The first candle latches the extreme (the colour is still bullish, so the
	// reversal is not accepted yet). The second reverses the colour and, on the
	// same candle, satisfies the CT Volume and EMA confirmation, while the LONG
	// trade is still open.
	e.Process(testInput(2, testCandle(2, 101, 100), -25, "green", "red", 101, 100))
	e.Process(testInput(3, testCandle(3, 100, 98), -26, "red", "red", 101, 98))

	if len(e.Signals()) <= before {
		t.Fatal("a setup confirmed while another trade is open must still produce a signal")
	}
	cur := e.Current()
	if cur != longSig {
		t.Fatalf("the open LONG trade must not be displaced, current=%+v", cur)
	}
	if longSig.Status != domain.StatusActive {
		t.Fatalf("the LONG trade must stay active, status=%s", longSig.Status)
	}
	var flagged bool
	for _, s := range e.Signals() {
		if s.OpenedWhileActive {
			flagged = true
			if s.SetupID == nil {
				t.Fatal("a signal opened while a trade was active must keep its setup link")
			}
		}
	}
	if !flagged {
		t.Fatal("the new signal must be flagged as opened while a trade was active")
	}
}

// TestSetupsExpireWithoutProgress is scenario H: a setup that can no longer
// confirm is terminated rather than kept alive forever.
func TestSetupsExpireWithoutProgress(t *testing.T) {
	e := setupEngine()
	e.Process(testInput(0, testCandle(0, 100, 101), -22, "green", "red", 100, 101))
	var st *domain.Setup
	for _, s := range e.Setups() {
		if s.Direction == domain.Short {
			st = s
		}
	}
	if st == nil {
		t.Fatal("expected a developing SHORT setup")
	}
	e.expireSetup(st, "test")
	if !st.State.Terminal() || st.InvalidationReason != "test" {
		t.Fatalf("expired setup state=%s reason=%q", st.State, st.InvalidationReason)
	}
	for _, live := range e.Setups() {
		if live.ID == st.ID {
			t.Fatal("an expired setup must not be reported as developing")
		}
	}
}
