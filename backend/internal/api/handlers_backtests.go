package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"github.com/signal-platform/backend/internal/domain"
	"github.com/signal-platform/backend/internal/live"
)

func (s *Server) getLiveStatus(c *gin.Context) {
	cfg, loaded := s.live.Config()
	snapshots := s.live.Snapshots()
	ready := map[string]live.StreamStatus{}
	for _, status := range s.live.EngineSession().Streams {
		ready[status.Exchange+"|"+status.Symbol+"|"+status.Timeframe] = status
	}
	summary := make([]gin.H, 0, len(snapshots))
	for _, snap := range snapshots {
		status, hasStatus := ready[snap.Exchange+"|"+snap.Symbol+"|"+snap.Timeframe]
		entry := gin.H{
			"exchange":         snap.Exchange,
			"symbol":           snap.Symbol,
			"timeframe":        snap.Timeframe,
			"price":            snap.Price,
			"state":            snap.State,
			"updatedAt":        snap.UpdatedAt,
			"hasError":         snap.Error != "",
			"error":            snap.Error,
			"direction":        snap.Direction,
			"updateId":         snap.UpdateID,
			"marketStale":      snap.MarketStale,
			"marketTime":       snap.Market.MarketTime,
			"connectionStatus": snap.Market.ConnectionStatus,
			"source":           snap.Market.Source,
		}
		if hasStatus {
			entry["forwardOnly"] = status
		}
		summary = append(summary, entry)
	}
	c.JSON(http.StatusOK, gin.H{
		"configLoaded": loaded,
		"config":       cfg,
		"streams":      summary,
		"count":        len(summary),
		"serverTime":   time.Now().UTC(),
	})
}

// getMarketPrices exposes the single authoritative latest price per symbol.
func (s *Server) getMarketPrices(c *gin.Context) {
	rows := s.live.Markets()
	c.JSON(http.StatusOK, gin.H{"data": rows, "serverTime": time.Now().UTC()})
}

// refreshLive runs one full application-wide refresh cycle. Duplicate
// concurrent calls share the in-flight cycle.
func (s *Server) refreshLive(c *gin.Context) {
	timeout := s.cfg.RefreshTimeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), timeout)
	defer cancel()
	report := s.live.Refresh(ctx)
	c.JSON(http.StatusOK, gin.H{
		"data": gin.H{
			"report":     report,
			"snapshots":  s.live.Snapshots(),
			"markets":    s.live.Markets(),
			"serverTime": time.Now().UTC(),
		},
	})
}

func (s *Server) getLiveSnapshots(c *gin.Context) {
	exchange := strings.ToLower(strings.TrimSpace(c.Query("exchange")))
	symbol := strings.ToUpper(strings.TrimSpace(c.Query("symbol")))
	timeframe := strings.TrimSpace(c.Query("timeframe"))
	all := s.live.Snapshots()
	out := make([]live.Snapshot, 0, len(all))
	for _, snap := range all {
		if exchange != "" && snap.Exchange != exchange {
			continue
		}
		if symbol != "" && snap.Symbol != symbol {
			continue
		}
		if timeframe != "" && snap.Timeframe != timeframe {
			continue
		}
		out = append(out, snap)
	}
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func (s *Server) getBacktestPreset(c *gin.Context) {
	preset, err := s.store.GetBacktestPreset(c.Request.Context())
	if err != nil {
		fail(c, http.StatusInternalServerError, "failed to load backtest preset: "+err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": preset})
}

func (s *Server) putBacktestPreset(c *gin.Context) {
	var body domain.BacktestConfig
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if err := body.Validate(); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.SaveBacktestPreset(c.Request.Context(), body); err != nil {
		fail(c, http.StatusInternalServerError, "failed to save backtest preset: "+err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": body})
}

func (s *Server) createBacktest(c *gin.Context) {
	var body domain.BacktestConfig
	if err := c.ShouldBindJSON(&body); err != nil {
		fail(c, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if err := body.Validate(); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	start, err := domain.ParseConfigTime(body.StartTime, body.Timezone)
	if err != nil {
		fail(c, http.StatusBadRequest, "invalid startTime: "+err.Error())
		return
	}
	end, err := domain.ParseConfigTime(body.EndTime, body.Timezone)
	if err != nil {
		fail(c, http.StatusBadRequest, "invalid endTime: "+err.Error())
		return
	}
	if !end.After(start) {
		fail(c, http.StatusBadRequest, "endTime must be after startTime")
		return
	}
	if end.Sub(start) < time.Minute {
		fail(c, http.StatusBadRequest, "the backtest period must be at least one minute")
		return
	}
	if adapter, ok := s.registry.Get(strings.ToLower(body.Exchange)); !ok || adapter == nil {
		fail(c, http.StatusBadRequest, "unsupported exchange")
		return
	}

	bt := domain.Backtest{
		Status:           "pending",
		Exchange:         strings.ToLower(body.Exchange),
		Symbol:           strings.ToUpper(body.Symbol),
		Timeframe:        body.Timeframe,
		EntrySensitivity: body.EntrySensitivity,
		ExitSensitivity:  body.ExitSensitivity,
		CapitalMode:      body.CapitalMode,
		StartTime:        start,
		EndTime:          end,
		Timezone:         body.Timezone,
		InitialCapital:   body.InitialCapital,
		Leverage:         body.Leverage,
		FeeRate:          body.FeeRate,
		RSILength:        body.RSILength,
		OpenSmoothing:    body.OpenSmoothing,
		CTMALength:       body.CTMALength,
		ConfigSnapshot: map[string]any{
			"initialCapital":   body.InitialCapital,
			"symbol":           strings.ToUpper(body.Symbol),
			"exchange":         strings.ToLower(body.Exchange),
			"entrySensitivity": body.EntrySensitivity,
			"exitSensitivity":  body.ExitSensitivity,
			"capitalMode":      body.CapitalMode,
			"timeframe":        body.Timeframe,
			"startTime":        start.Format(time.RFC3339),
			"endTime":          end.Format(time.RFC3339),
			"timezone":         body.Timezone,
			"leverage":         body.Leverage,
			"feeRate":          body.FeeRate,
			"ctMaLength":       body.CTMALength,
			"rsiLength":        body.RSILength,
			"openSmoothing":    body.OpenSmoothing,
			"calculationMode":  body.DataMode,
		},
	}
	if err := s.store.CreateBacktest(c.Request.Context(), &bt); err != nil {
		fail(c, http.StatusInternalServerError, "failed to create backtest: "+err.Error())
		return
	}
	if !s.backtests.Enqueue(bt.ID) {
		_ = s.store.FailBacktest(c.Request.Context(), bt.ID, "the backtest queue is busy; submit the job again")
		fail(c, http.StatusServiceUnavailable, "the backtest queue is busy; submit the job again")
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"data": bt})
}

func (s *Server) listBacktests(c *gin.Context) {
	limit, offset := parseLimitOffset(c, 50, 200)
	items, total, err := s.store.ListBacktests(c.Request.Context(), limit, offset)
	if err != nil {
		fail(c, http.StatusInternalServerError, "failed to load backtests: "+err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": items, "total": total, "limit": limit, "offset": offset})
}

func (s *Server) getBacktest(c *gin.Context) {
	id, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	bt, err := s.store.GetBacktest(c.Request.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			fail(c, http.StatusNotFound, "backtest not found")
			return
		}
		fail(c, http.StatusInternalServerError, "failed to load backtest: "+err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": bt})
}

func (s *Server) listBacktestTrades(c *gin.Context) {
	id, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	if _, err := s.store.GetBacktest(c.Request.Context(), id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			fail(c, http.StatusNotFound, "backtest not found")
			return
		}
		fail(c, http.StatusInternalServerError, "failed to load backtest: "+err.Error())
		return
	}
	limit, offset := parseLimitOffset(c, 100, 500)
	trades, total, err := s.store.ListBacktestTrades(c.Request.Context(), id, limit, offset)
	if err != nil {
		fail(c, http.StatusInternalServerError, "failed to load trades: "+err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": trades, "total": total, "limit": limit, "offset": offset})
}

func (s *Server) deleteBacktest(c *gin.Context) {
	id, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	if err := s.store.DeleteBacktest(c.Request.Context(), id); err != nil {
		if strings.Contains(err.Error(), "not found") {
			fail(c, http.StatusNotFound, "backtest not found")
			return
		}
		fail(c, http.StatusInternalServerError, "failed to delete backtest: "+err.Error())
		return
	}
	c.Status(http.StatusNoContent)
}
