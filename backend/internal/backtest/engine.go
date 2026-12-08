package backtest

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/signal-platform/backend/internal/algorithm"
	"github.com/signal-platform/backend/internal/domain"
	"github.com/signal-platform/backend/internal/exchange"
	"github.com/signal-platform/backend/internal/store"
	"github.com/signal-platform/backend/internal/strategy"
)

type Engine struct {
	store      *store.Store
	registry   *exchange.Registry
	log        *slog.Logger
	maxCandles int
	queue      chan uuid.UUID
	wg         sync.WaitGroup
}

func New(st *store.Store, registry *exchange.Registry, log *slog.Logger, maxCandles int) *Engine {
	return &Engine{
		store:      st,
		registry:   registry,
		log:        log,
		maxCandles: maxCandles,
		queue:      make(chan uuid.UUID, 100),
	}
}

func (e *Engine) Start(ctx context.Context, workers int) {
	if workers < 1 {
		workers = 1
	}
	for i := 0; i < workers; i++ {
		e.wg.Add(1)
		go func(worker int) {
			defer e.wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case id := <-e.queue:
					e.runJob(ctx, id)
				}
			}
		}(i)
	}
}

func (e *Engine) Wait() { e.wg.Wait() }

func (e *Engine) Enqueue(id uuid.UUID) bool {
	select {
	case e.queue <- id:
		return true
	case <-time.After(2 * time.Second):
		return false
	}
}

type rawTrade struct {
	signal      *domain.Signal
	entryPrice  float64
	exitPrice   float64
	entryTime   time.Time
	exitTime    time.Time
	entryCandle *domain.Candle
	exitCandle  *domain.Candle
	exitReason  string
}

func (e *Engine) runJob(ctx context.Context, id uuid.UUID) {
	log := e.log.With("backtest_id", id)
	defer func() {
		if r := recover(); r != nil {
			log.Error("backtest panic", "panic", r)
			_ = e.store.FailBacktest(context.Background(), id, fmt.Sprintf("internal error: %v", r))
		}
	}()

	if err := e.run(ctx, id, log); err != nil {
		log.Error("backtest failed", "error", err)
		_ = e.store.FailBacktest(context.Background(), id, err.Error())
	}
}

// backtestCalculationMode resolves the calculation mode recorded with the run.
// The mode travels in the immutable config snapshot so older runs keep the
// meaning they were created with.
func backtestCalculationMode(bt domain.Backtest) (mode, fidelity, note string) {
	mode = domain.DataModeCandleClose
	if raw, ok := bt.ConfigSnapshot["calculationMode"]; ok {
		if v, ok := raw.(string); ok && v != "" {
			mode = v
		}
	}
	if mode != domain.DataModeRealTime {
		return domain.DataModeCandleClose, domain.BacktestFidelityExact, ""
	}
	return domain.DataModeRealTime, domain.BacktestFidelityApproximate,
		"Real-time mode backtested on closed candles: forming-candle recalculation needs tick data, which is not available for historical periods."
}

func (e *Engine) run(ctx context.Context, id uuid.UUID, log *slog.Logger) error {
	bt, err := e.store.GetBacktest(ctx, id)
	if err != nil {
		return fmt.Errorf("load backtest: %w", err)
	}
	if bt.Status == "completed" {
		return nil
	}
	if err := e.store.StartBacktest(ctx, id); err != nil {
		return fmt.Errorf("start backtest: %w", err)
	}
	_ = e.store.UpdateBacktestProgress(ctx, id, 3, 0)

	algoCfg := domain.AlgoConfig{
		EntrySensitivity: bt.EntrySensitivity,
		ExitSensitivity:  bt.ExitSensitivity,
		RSILength:        bt.RSILength,
		OpenSmoothing:    bt.OpenSmoothing,
		CTMALength:       bt.CTMALength,
		CTMAType:         "SMA",
		UpperBand:        20,
		UpperExtreme:     30,
		LowerBand:        -20,
		LowerExtreme:     -30,
		Capital:          bt.InitialCapital,
		Leverage:         bt.Leverage,
		FeeRate:          bt.FeeRate,
	}
	if err := algoCfg.Validate(); err != nil {
		return fmt.Errorf("invalid stored configuration: %w", err)
	}

	adapter, ok := e.registry.Get(bt.Exchange)
	if !ok {
		return fmt.Errorf("exchange %q is not available", bt.Exchange)
	}
	duration, err := domain.TimeframeDuration(bt.Timeframe)
	if err != nil {
		return err
	}

	// Warm-up history comes from the same central definition the live path uses,
	// so a backtest and the live session initialize the indicators identically.
	warmupBars := strategy.WarmupBars(algoCfg)
	fetchStart := bt.StartTime.Add(-time.Duration(warmupBars) * duration)
	log = log.With("exchange", bt.Exchange, "symbol", bt.Symbol, "timeframe", bt.Timeframe,
		"start", bt.StartTime, "end", bt.EndTime)

	candles, err := exchange.FetchClosedRange(ctx, adapter, bt.Symbol, bt.Timeframe, fetchStart, bt.EndTime,
		e.maxCandles+warmupBars+10)
	if err != nil {
		return fmt.Errorf("fetch historical candles: %w", err)
	}
	if len(candles) == 0 {
		return fmt.Errorf("no closed candles returned for the selected period")
	}
	_ = e.store.UpdateBacktestProgress(ctx, id, 30, 0)

	// Real-time simulation needs the intrabar path of every replayed candle, so
	// the mode is resolved before the loop, not inside it.
	calcMode, fidelity, fidelityNote := backtestCalculationMode(bt)
	realtime := calcMode == domain.DataModeRealTime
	steps := 1
	if realtime {
		steps = intrabarSteps
		fidelity = domain.BacktestFidelitySimulated
		fidelityNote = "Real-time mode simulated from OHLC: each candle is replayed as an intrabar path " +
			"(open → first extreme → second extreme → close) and the provisional indicators are recalculated at every step, " +
			"the same way the live manager does on each tick. Tick order inside a candle is not recorded in historical data, " +
			"so a rare sequence inside the candle can still differ from live."
	}

	inRange := make([]domain.Candle, 0, len(candles))
	for _, c := range candles {
		if !c.OpenTime.Before(bt.StartTime) && !c.CloseTime.After(bt.EndTime) && c.Closed {
			inRange = append(inRange, c)
		}
	}
	if len(inRange) == 0 {
		return fmt.Errorf("no closed candles fall inside the selected reference period")
	}
	if len(inRange) > e.maxCandles {
		return fmt.Errorf("selected period contains %d candles; maximum is %d", len(inRange), e.maxCandles)
	}

	inds := strategy.NewIndicatorSet(algoCfg)
	var snap strategy.Snapshot
	warmupUsed := 0
	for _, c := range candles {
		if !c.OpenTime.Before(bt.StartTime) {
			break
		}
		snap = inds.Update(c)
		warmupUsed++
	}
	// Parity diagnostics: the first and last indicator values of the replayed
	// period are recorded so a live session and a backtest can be compared
	// numerically instead of by eye.
	var firstSnap strategy.Snapshot
	haveFirst := false

	engine := algorithm.New(algoCfg, bt.Exchange, bt.Symbol, bt.Timeframe)
	if snap.HARSI.Ready {
		engine.Seed(snap.HARSI.Close, snap.HARSI.Color, snap.HARSI.Close)
	}

	var rawTrades []rawTrade
	var open *rawTrade
	lastInRange := inRange[len(inRange)-1]
	lastProgress := time.Now()

	for i, c := range inRange {
		prevCurrent := engine.Current()
		snap = inds.Update(c)
		if !haveFirst && snap.HARSI.Ready {
			firstSnap = snap
			haveFirst = true
		}
		if snap.HARSI.Ready {
			engine.Process(strategy.InputFrom(c, snap))
		}
		if realtime {
			simulateIntrabar(engine, inds, c, snap, steps)
		}

		if open != nil && prevCurrent != nil && prevCurrent == open.signal && prevCurrent.ExitTime != nil && prevCurrent.ExitPrice != nil {
			open.exitPrice = *prevCurrent.ExitPrice
			open.exitTime = *prevCurrent.ExitTime
			open.exitCandle = prevCurrent.ExitCandle
			open.exitReason = prevCurrent.ExitReason
			if open.exitReason == "" {
				open.exitReason = "EXIT_SIGNAL"
			}
			rawTrades = append(rawTrades, *open)
			open = nil
		}
		if open == nil {
			if cur := engine.Current(); cur != nil && cur.EntryTime != nil && cur.EntryPrice != nil {
				open = &rawTrade{
					signal:      cur,
					entryPrice:  *cur.EntryPrice,
					entryTime:   *cur.EntryTime,
					entryCandle: cur.EntryCandle,
				}
			}
		}

		if time.Since(lastProgress) > 1500*time.Millisecond || i == len(inRange)-1 {
			progress := 30 + int(float64(i+1)/float64(len(inRange))*65)
			_ = e.store.UpdateBacktestProgress(ctx, id, progress, i+1)
			lastProgress = time.Now()
		}
	}

	if open != nil {
		copyCandle := lastInRange
		open.exitPrice = lastInRange.Close
		open.exitTime = lastInRange.OpenTime
		open.exitCandle = &copyCandle
		open.exitReason = "END_OF_PERIOD"
		rawTrades = append(rawTrades, *open)
	}

	trades, summary := buildResults(rawTrades, bt)
	summary.CalculationMode = calcMode
	summary.WarmupBarsUsed = warmupUsed
	if haveFirst {
		summary.FirstHARSIOpen = firstSnap.HARSI.Open
		summary.FirstHARSIClose = firstSnap.HARSI.Close
	}
	if snap.HARSI.Ready {
		summary.LastHARSIOpen = snap.HARSI.Open
		summary.LastHARSIClose = snap.HARSI.Close
		summary.LastHARSIColor = snap.HARSI.Color
	}
	summary.LastPriceEMA = snap.CT.PriceEMA
	summary.LastPricePosition = snap.CT.PricePosition
	summary.LastClosePrice = lastInRange.Close
	summary.Fidelity = fidelity
	summary.FidelityNote = fidelityNote
	if err := e.store.CompleteBacktest(ctx, id, summary, trades, len(inRange)); err != nil {
		return fmt.Errorf("persist backtest results: %w", err)
	}
	log.Info("backtest completed", "trades", summary.TotalTrades, "final_capital", summary.FinalCapital,
		"return_pct", summary.TotalReturnPct, "candles", len(inRange))
	return nil
}

func buildResults(raw []rawTrade, bt domain.Backtest) ([]domain.BacktestTrade, domain.BacktestSummary) {
	mode := bt.CapitalMode
	if mode == "" {
		mode = domain.CapitalModeCompound
	}
	capital := bt.InitialCapital // running margin in compound mode
	equity := bt.InitialCapital  // aggregate equity curve
	peak := bt.InitialCapital
	trades := make([]domain.BacktestTrade, 0, len(raw))
	summary := domain.BacktestSummary{InitialCapital: bt.InitialCapital, CapitalMode: mode}

	var sumNet, sumWinNet, sumLossNet float64

	for _, rt := range raw {
		if rt.entryPrice <= 0 || rt.exitPrice <= 0 {
			continue
		}
		if mode == domain.CapitalModeCompound && capital <= 0.0000001 {
			summary.TerminatedEarly = true
			break
		}

		margin := bt.InitialCapital
		if mode == domain.CapitalModeCompound {
			margin = capital
		}
		if margin <= 0 {
			summary.TerminatedEarly = true
			break
		}
		notional := margin * bt.Leverage
		quantity := notional / rt.entryPrice
		entryNotional := quantity * rt.entryPrice
		exitNotional := quantity * rt.exitPrice
		fees := (entryNotional + exitNotional) * bt.FeeRate
		gross := rt.signal.Direction.Sign() * (rt.exitPrice - rt.entryPrice) * quantity
		net := gross - fees
		liquidated := false
		if net <= -margin {
			net = -margin
			liquidated = true
		}
		finalCapital := margin + net
		if finalCapital < 0 {
			finalCapital = 0
		}
		pnlPct := 0.0
		if margin > 0 {
			pnlPct = net / margin * 100
		}

		exitSensitivity := rt.signal.ExitSensitivity
		if exitSensitivity == "" {
			exitSensitivity = bt.ExitSensitivity
		}
		reason := rt.exitReason
		if liquidated && reason != "LIQUIDATION" {
			reason = "LIQUIDATION"
		}
		trade := domain.BacktestTrade{
			BacktestID:      bt.ID,
			Seq:             len(trades) + 1,
			Direction:       rt.signal.Direction,
			EntryPrice:      rt.entryPrice,
			ExitPrice:       rt.exitPrice,
			EntryTime:       rt.entryTime,
			ExitTime:        rt.exitTime,
			EntryCandle:     domain.CandleToMap(rt.entryCandle),
			ExitCandle:      domain.CandleToMap(rt.exitCandle),
			Quantity:        quantity,
			Margin:          margin,
			Notional:        notional,
			Leverage:        bt.Leverage,
			Fees:            fees,
			GrossPnL:        gross,
			NetPnL:          net,
			PnLPct:          pnlPct,
			InitialCapital:  margin,
			FinalCapital:    finalCapital,
			ExitReason:      reason,
			ExitSensitivity: exitSensitivity,
			Liquidated:      liquidated,
			CreatedAt:       time.Now().UTC(),
		}
		trades = append(trades, trade)

		summary.TotalFees += fees
		if gross >= 0 {
			summary.GrossProfit += gross
		} else {
			summary.GrossLoss += gross
		}
		sumNet += net
		if net > 0 {
			summary.Wins++
			sumWinNet += net
		} else if net < 0 {
			summary.Losses++
			sumLossNet += net
		} else {
			summary.Breakeven++
		}
		if liquidated {
			summary.LiquidatedTrades++
		}

		if mode == domain.CapitalModeCompound {
			capital = finalCapital
			equity = capital
		} else {
			equity += net
		}
		if equity > peak {
			peak = equity
		}
		dd := 0.0
		if peak > 0 {
			dd = (peak - equity) / peak * 100
		}
		if dd > summary.MaxDrawdownPct {
			summary.MaxDrawdownPct = dd
		}
	}

	summary.TotalTrades = len(trades)
	if mode == domain.CapitalModeCompound {
		summary.FinalCapital = capital
	} else {
		summary.FinalCapital = equity
	}
	if summary.FinalCapital < 0 {
		summary.FinalCapital = 0
	}
	summary.TotalPnL = summary.FinalCapital - bt.InitialCapital
	if bt.InitialCapital > 0 {
		summary.TotalReturnPct = summary.TotalPnL / bt.InitialCapital * 100
	}
	if summary.TotalTrades > 0 {
		summary.WinRate = float64(summary.Wins) / float64(summary.TotalTrades) * 100
		summary.AveragePnL = sumNet / float64(summary.TotalTrades)
	}
	if summary.Wins > 0 {
		summary.AverageWin = sumWinNet / float64(summary.Wins)
	}
	if summary.Losses > 0 {
		summary.AverageLoss = sumLossNet / float64(summary.Losses)
	}
	if mode == domain.CapitalModeCompound && summary.FinalCapital <= 0.0000001 && summary.TotalTrades < len(raw) {
		summary.TerminatedEarly = true
	}
	if math.IsNaN(summary.TotalReturnPct) {
		summary.TotalReturnPct = 0
	}
	return trades, summary
}

// intrabarSteps is how many provisional steps each candle is replayed in when a
// real-time run is simulated. Four steps (open, first extreme, second extreme,
// close) is the most a single OHLC candle can support: the true tick order
// between the high and the low is not recorded, and more steps would invent
// information rather than use it.
const intrabarSteps = 4

// intrabarPath returns the price path a closed candle is replayed along. The
// direction of the bar decides which extreme came first: a bullish candle moves
// up before it retraces, a bearish one moves down first. That is the convention
// every OHLC-only simulator has to choose, and it is the one that does not
// contradict the candle's own open/close.
func intrabarPath(c domain.Candle) []float64 {
	if c.High <= 0 || c.Low <= 0 {
		return nil
	}
	first, second := c.High, c.Low
	if c.Close < c.Open {
		first, second = c.Low, c.High
	}
	return []float64{c.Open, first, second, c.Close}
}

// simulateIntrabar replays one closed candle as a sequence of forming-candle
// steps and feeds each step to the engine.
//
// The confirmed indicator state is never mutated: every step is a preview on top
// of it (strategy.IndicatorSet.Preview clones the indicators), which is exactly
// what the live manager does on every tick. The engine therefore sees the same
// kind of event in a backtest as it does live.
func simulateIntrabar(engine *algorithm.Engine, inds *strategy.IndicatorSet, c domain.Candle, snap strategy.Snapshot, steps int) {
	if !snap.HARSI.Ready || engine == nil || inds == nil {
		return
	}
	path := intrabarPath(c)
	if len(path) == 0 {
		return
	}
	if steps > 0 && steps < len(path) {
		path = path[:steps]
	}
	// The provisional candle is the forming one: it has not closed yet, so the
	// engine treats it as the current open candle and only the intrabar rules
	// (the extreme exit) act on it.
	engine.SetCalculationMode(domain.DataModeRealTime)
	defer engine.SetCalculationMode(domain.DataModeCandleClose)

	forming := c
	forming.Closed = false
	for i, price := range path {
		if i == 0 {
			continue // the open price is the confirmed candle's own open
		}
		forming.Close = price
		if i == 1 && price > forming.Open {
			forming.High = price
		}
		if i >= 2 && price > forming.High {
			forming.High = price
		}
		if price < forming.Low {
			forming.Low = price
		}
		preview := inds.Preview(forming)
		if !preview.HARSI.Ready {
			continue
		}
		engine.SimulateTick(strategy.InputFrom(forming, preview), price)
	}
}
