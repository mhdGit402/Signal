package backtest

import (
	"math"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/signal-platform/backend/internal/domain"
)

func almost(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-6 {
		t.Fatalf("%s=%v want %v", name, got, want)
	}
}

func TestBuildResultsPositionSizingFeesAndCompounding(t *testing.T) {
	bt := domain.Backtest{
		ID:             uuid.New(),
		InitialCapital: 1000,
		Leverage:       10,
		FeeRate:        0.001,
	}
	raw := []rawTrade{
		{signal: &domain.Signal{Direction: domain.Long}, entryPrice: 100, exitPrice: 110},
		{signal: &domain.Signal{Direction: domain.Short}, entryPrice: 110, exitPrice: 100},
	}
	trades, summary := buildResults(raw, bt)
	if len(trades) != 2 {
		t.Fatalf("trades=%d want 2", len(trades))
	}

	first := trades[0]
	almost(t, "first margin", first.Margin, 1000)
	almost(t, "first notional", first.Notional, 10000)
	almost(t, "first quantity", first.Quantity, 100)
	almost(t, "first fees", first.Fees, 21)
	almost(t, "first gross", first.GrossPnL, 1000)
	almost(t, "first net", first.NetPnL, 979)
	almost(t, "first final capital", first.FinalCapital, 1979)
	almost(t, "first pnl pct", first.PnLPct, 97.9)
	if trades[0].Seq != 1 || trades[1].Seq != 2 {
		t.Fatalf("sequence numbers are not contiguous: %d, %d", trades[0].Seq, trades[1].Seq)
	}

	second := trades[1]
	quantity := 1979.0 * 10 / 110.0
	gross := (110.0 - 100.0) * quantity
	fees := (quantity*110.0 + quantity*100.0) * 0.001
	almost(t, "second quantity", second.Quantity, quantity)
	almost(t, "second gross", second.GrossPnL, gross)
	almost(t, "second fees", second.Fees, fees)
	almost(t, "second net", second.NetPnL, gross-fees)
	almost(t, "second final capital", second.FinalCapital, 1979+gross-fees)
	almost(t, "second pnl pct", second.PnLPct, (gross-fees)/1979*100)

	almost(t, "final capital", summary.FinalCapital, 1979+gross-fees)
	almost(t, "total pnl", summary.TotalPnL, 979+gross-fees)
	almost(t, "return pct", summary.TotalReturnPct, (979+gross-fees)/1000*100)
	almost(t, "total fees", summary.TotalFees, 21+fees)
	if summary.TotalTrades != 2 || summary.Wins != 2 || summary.Losses != 0 {
		t.Fatalf("summary counts = %+v", summary)
	}
	if summary.WinRate != 100 {
		t.Fatalf("win rate=%v want 100", summary.WinRate)
	}
	if summary.MaxDrawdownPct != 0 {
		t.Fatalf("max drawdown=%v want 0", summary.MaxDrawdownPct)
	}
}

func TestBuildResultsClampsLossAtAvailableCapital(t *testing.T) {
	bt := domain.Backtest{
		ID:             uuid.New(),
		InitialCapital: 1000,
		Leverage:       10,
		FeeRate:        0.001,
	}
	raw := []rawTrade{
		// 10x leverage: a 10% adverse move plus fees exceeds the account.
		{signal: &domain.Signal{Direction: domain.Long}, entryPrice: 100, exitPrice: 90},
		{signal: &domain.Signal{Direction: domain.Long}, entryPrice: 100, exitPrice: 120},
	}
	trades, summary := buildResults(raw, bt)
	if len(trades) != 1 {
		t.Fatalf("trades=%d want 1 (account is wiped out before trade 2)", len(trades))
	}
	almost(t, "net pnl", trades[0].NetPnL, -1000)
	almost(t, "final capital", trades[0].FinalCapital, 0)
	almost(t, "summary final", summary.FinalCapital, 0)
	almost(t, "summary pnl", summary.TotalPnL, -1000)
	almost(t, "summary return", summary.TotalReturnPct, -100)
	if summary.MaxDrawdownPct != 100 {
		t.Fatalf("max drawdown=%v want 100", summary.MaxDrawdownPct)
	}
	if summary.Losses != 1 {
		t.Fatalf("losses=%d want 1", summary.Losses)
	}
}

func TestBuildResultsTracksDrawdown(t *testing.T) {
	bt := domain.Backtest{
		ID:             uuid.New(),
		InitialCapital: 1000,
		Leverage:       1,
		FeeRate:        0,
	}
	raw := []rawTrade{
		{signal: &domain.Signal{Direction: domain.Long}, entryPrice: 100, exitPrice: 200}, // +1000 -> 2000
		{signal: &domain.Signal{Direction: domain.Long}, entryPrice: 100, exitPrice: 75},  // -500 -> 1500
	}
	trades, summary := buildResults(raw, bt)
	if len(trades) != 2 {
		t.Fatalf("trades=%d want 2", len(trades))
	}
	almost(t, "final capital", summary.FinalCapital, 1500)
	almost(t, "max drawdown", summary.MaxDrawdownPct, 25)
}

func TestBuildResultsEmpty(t *testing.T) {
	bt := domain.Backtest{ID: uuid.New(), InitialCapital: 2500, Leverage: 2, FeeRate: 0.001}
	trades, summary := buildResults(nil, bt)
	if len(trades) != 0 {
		t.Fatalf("trades=%d want 0", len(trades))
	}
	almost(t, "final capital", summary.FinalCapital, 2500)
	almost(t, "return pct", summary.TotalReturnPct, 0)
	if summary.TotalTrades != 0 || summary.WinRate != 0 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
}

func TestBuildResultsSkipsTradesWithoutValidPrices(t *testing.T) {
	bt := domain.Backtest{ID: uuid.New(), InitialCapital: 1000, Leverage: 1, FeeRate: 0}
	raw := []rawTrade{
		{signal: &domain.Signal{Direction: domain.Long}, entryPrice: 0, exitPrice: 100},
		{signal: &domain.Signal{Direction: domain.Long}, entryPrice: 100, exitPrice: 110},
	}
	trades, summary := buildResults(raw, bt)
	if len(trades) != 1 {
		t.Fatalf("trades=%d want 1", len(trades))
	}
	almost(t, "final capital", summary.FinalCapital, 1100)
}

func TestRawTradeUsesSignalEntryAndExitCandles(t *testing.T) {
	// Guard the no-lookahead contract at the result-building layer: persisted
	// trade prices/times are exactly the values captured by the engine.
	entryTime := time.Date(2025, 1, 1, 1, 0, 0, 0, time.UTC)
	exitTime := entryTime.Add(10 * time.Minute)
	raw := []rawTrade{{
		signal:     &domain.Signal{Direction: domain.Long},
		entryPrice: 100, exitPrice: 105,
		entryTime: entryTime, exitTime: exitTime,
	}}
	bt := domain.Backtest{ID: uuid.New(), InitialCapital: 1000, Leverage: 1, FeeRate: 0}
	trades, _ := buildResults(raw, bt)
	if !trades[0].EntryTime.Equal(entryTime) || !trades[0].ExitTime.Equal(exitTime) {
		t.Fatalf("trade times were altered: %v -> %v", trades[0].EntryTime, trades[0].ExitTime)
	}
}
