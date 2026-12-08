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

func (s *Server) listSignals(c *gin.Context) {
	limit, offset := parseLimitOffset(c, 50, 200)
	f := store.SignalFilter{
		Exchange:    strings.ToLower(strings.TrimSpace(c.Query("exchange"))),
		Symbol:      strings.ToUpper(strings.TrimSpace(c.Query("symbol"))),
		Timeframe:   strings.TrimSpace(c.Query("timeframe")),
		Sensitivity: strings.ToLower(strings.TrimSpace(c.Query("sensitivity"))),
		Direction:   strings.ToUpper(strings.TrimSpace(c.Query("direction"))),
		Statuses:    splitCSVUpper(c.Query("status")),
		Limit:       limit,
		Offset:      offset,
	}
	from, err := parseQueryTime(c, "from")
	if err != nil {
		fail(c, http.StatusBadRequest, "invalid from: "+err.Error())
		return
	}
	to, err := parseQueryTime(c, "to")
	if err != nil {
		fail(c, http.StatusBadRequest, "invalid to: "+err.Error())
		return
	}
	f.From = from
	f.To = to

	signals, total, err := s.store.ListSignals(c.Request.Context(), f)
	if err != nil {
		fail(c, http.StatusInternalServerError, "failed to load signals: "+err.Error())
		return
	}
	if signals == nil {
		signals = []domain.Signal{}
	}
	c.JSON(http.StatusOK, gin.H{"data": signals, "total": total, "limit": limit, "offset": offset})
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
