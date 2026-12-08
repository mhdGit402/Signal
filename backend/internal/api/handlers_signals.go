package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"github.com/signal-platform/backend/internal/domain"
	"github.com/signal-platform/backend/internal/store"
)

// parseSignalFilter builds the shared predicate used by both the history table
// and its summary. Every filter is optional; only supplied values are applied.
func (s *Server) parseSignalFilter(c *gin.Context) (store.SignalFilter, bool) {
	limit, offset := parseLimitOffset(c, 50, 200)
	entry := strings.ToLower(strings.TrimSpace(c.Query("entrySensitivity")))
	if entry == "" {
		// Backwards-compatible alias for older clients.
		entry = strings.ToLower(strings.TrimSpace(c.Query("sensitivity")))
	}
	exit := strings.ToLower(strings.TrimSpace(c.Query("exitSensitivity")))
	if entry != "" && !domain.ValidEntrySensitivity(entry) {
		fail(c, http.StatusBadRequest, "entrySensitivity must be regular or high")
		return store.SignalFilter{}, false
	}
	if exit != "" && !domain.ValidExitSensitivity(exit) {
		fail(c, http.StatusBadRequest, "exitSensitivity must be regular or extreme")
		return store.SignalFilter{}, false
	}
	f := store.SignalFilter{
		Exchange:         strings.ToLower(strings.TrimSpace(c.Query("exchange"))),
		Symbol:           strings.ToUpper(strings.TrimSpace(c.Query("symbol"))),
		Timeframe:        strings.TrimSpace(c.Query("timeframe")),
		EntrySensitivity: entry,
		ExitSensitivity:  exit,
		Direction:        strings.ToUpper(strings.TrimSpace(c.Query("direction"))),
		Statuses:         splitCSVUpper(c.Query("status")),
		Limit:            limit,
		Offset:           offset,
	}
	if f.Timeframe != "" && !domain.ValidTimeframe(f.Timeframe) {
		fail(c, http.StatusBadRequest, "unsupported timeframe")
		return store.SignalFilter{}, false
	}
	if f.Symbol != "" {
		exists, err := s.store.SymbolEnabled(c.Request.Context(), f.Symbol)
		if err != nil {
			fail(c, http.StatusInternalServerError, "failed to validate symbol: "+err.Error())
			return store.SignalFilter{}, false
		}
		if !exists {
			fail(c, http.StatusBadRequest, "symbol is not configured or enabled")
			return store.SignalFilter{}, false
		}
	}
	from, err := parseQueryTime(c, "from")
	if err != nil {
		fail(c, http.StatusBadRequest, "invalid from: "+err.Error())
		return store.SignalFilter{}, false
	}
	to, err := parseQueryTime(c, "to")
	if err != nil {
		fail(c, http.StatusBadRequest, "invalid to: "+err.Error())
		return store.SignalFilter{}, false
	}
	f.From = from
	f.To = to
	return f, true
}

func (s *Server) listSignals(c *gin.Context) {
	f, ok := s.parseSignalFilter(c)
	if !ok {
		return
	}
	signals, total, err := s.store.ListSignals(c.Request.Context(), f)
	if err != nil {
		fail(c, http.StatusInternalServerError, "failed to load signals: "+err.Error())
		return
	}
	if signals == nil {
		signals = []domain.Signal{}
	}
	c.JSON(http.StatusOK, gin.H{"data": signals, "total": total, "limit": f.Limit, "offset": f.Offset})
}

func (s *Server) summarizeSignals(c *gin.Context) {
	f, ok := s.parseSignalFilter(c)
	if !ok {
		return
	}
	summary, err := s.store.SummarizeSignals(c.Request.Context(), f)
	if err != nil {
		fail(c, http.StatusInternalServerError, "failed to summarize signals: "+err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": summary})
}

func (s *Server) listActiveSignals(c *gin.Context) {
	signals, err := s.store.ListActiveSignals(c.Request.Context())
	if err != nil {
		fail(c, http.StatusInternalServerError, "failed to load active signals: "+err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": signals})
}

func (s *Server) getSignal(c *gin.Context) {
	id, ok := parseUUIDParam(c, "id")
	if !ok {
		return
	}
	sig, err := s.store.GetSignal(c.Request.Context(), id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			fail(c, http.StatusNotFound, "signal not found")
			return
		}
		fail(c, http.StatusInternalServerError, "failed to load signal: "+err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": sig})
}
