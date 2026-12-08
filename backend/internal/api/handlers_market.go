package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/signal-platform/backend/internal/domain"
	"github.com/signal-platform/backend/internal/exchange"
)

func (s *Server) listExchanges(c *gin.Context) {
	exchanges, err := s.store.ListExchanges(c.Request.Context())
	if err != nil {
		fail(c, http.StatusInternalServerError, "failed to load exchanges: "+err.Error())
		return
	}
	seen := map[string]bool{}
	for _, e := range exchanges {
		seen[e.Code] = true
	}
	for _, code := range s.registry.Codes() {
		if !seen[code] {
			if a, ok := s.registry.Get(code); ok {
				exchanges = append(exchanges, domain.Exchange{Code: code, Name: a.Name(), Enabled: true})
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": exchanges})
}

func (s *Server) patchExchange(c *gin.Context) {
	code := strings.ToLower(strings.TrimSpace(c.Param("code")))
	if _, ok := s.registry.Get(code); !ok {
		fail(c, http.StatusNotFound, "exchange is not supported")
		return
	}
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.Enabled == nil {
		fail(c, http.StatusBadRequest, "enabled is required")
		return
	}
	if err := s.store.SetExchangeEnabled(c.Request.Context(), code, *body.Enabled); err != nil {
		fail(c, http.StatusInternalServerError, "failed to update exchange: "+err.Error())
		return
	}
	s.live.Reload()
	c.JSON(http.StatusOK, gin.H{"code": code, "enabled": *body.Enabled})
}

func (s *Server) listMarkets(c *gin.Context) {
	ctx := c.Request.Context()
	pairs, err := s.store.ListPairs(ctx)
	if err != nil {
		fail(c, http.StatusInternalServerError, "failed to load trading pairs: "+err.Error())
		return
	}
	exchanges, err := s.store.ListExchanges(ctx)
	if err != nil {
		fail(c, http.StatusInternalServerError, "failed to load exchanges: "+err.Error())
		return
	}
	var codes []string
	for _, e := range exchanges {
		if e.Enabled {
			if _, ok := s.registry.Get(e.Code); ok {
				codes = append(codes, e.Code)
			}
		}
	}
	type market struct {
		Symbol     string   `json:"symbol"`
		BaseAsset  string   `json:"baseAsset"`
		QuoteAsset string   `json:"quoteAsset"`
		Enabled    bool     `json:"enabled"`
		Exchanges  []string `json:"exchanges"`
	}
	out := make([]market, 0, len(pairs))
	for _, p := range pairs {
		out = append(out, market{
			Symbol:     p.Symbol,
			BaseAsset:  p.BaseAsset,
			QuoteAsset: p.QuoteAsset,
			Enabled:    p.Enabled,
			Exchanges:  append([]string(nil), codes...),
		})
	}
	c.JSON(http.StatusOK, gin.H{"data": out})
}

func (s *Server) getCandles(c *gin.Context) {
	ctx := c.Request.Context()
	exchangeCode := strings.ToLower(strings.TrimSpace(c.Query("exchange")))
	symbol := strings.ToUpper(strings.TrimSpace(c.Query("symbol")))
	timeframe := strings.TrimSpace(c.Query("timeframe"))
	if exchangeCode == "" || symbol == "" || timeframe == "" {
		fail(c, http.StatusBadRequest, "exchange, symbol and timeframe are required")
		return
	}
	if !domain.ValidTimeframe(timeframe) {
		fail(c, http.StatusBadRequest, "unsupported timeframe")
		return
	}
	adapter, ok := s.registry.Get(exchangeCode)
	if !ok {
		fail(c, http.StatusNotFound, "exchange is not supported")
		return
	}
	limit, _ := parseLimitOffset(c, 300, 1000)

	var candles []domain.Candle
	var err error
	start, serr := parseQueryTime(c, "start")
	if serr != nil {
		fail(c, http.StatusBadRequest, "invalid start: "+serr.Error())
		return
	}
	end, eerr := parseQueryTime(c, "end")
	if eerr != nil {
		fail(c, http.StatusBadRequest, "invalid end: "+eerr.Error())
		return
	}
	if start != nil || end != nil {
		if start == nil {
			st := time.Now().UTC().Add(-24 * time.Hour)
			start = &st
		}
		if end == nil {
			en := time.Now().UTC()
			end = &en
		}
		candles, err = exchange.FetchRange(ctx, adapter, symbol, timeframe, *start, *end, limit)
	} else {
		candles, err = exchange.FetchRecent(ctx, adapter, symbol, timeframe, limit)
	}
	if err != nil {
		fail(c, http.StatusBadGateway, "failed to fetch candles: "+err.Error())
		return
	}
	var closed []domain.Candle
	for _, candle := range candles {
		if candle.Closed {
			closed = append(closed, candle)
		}
	}
	if len(closed) > 0 {
		_ = s.store.UpsertCandles(ctx, closed)
	}
	c.JSON(http.StatusOK, gin.H{"data": candles})
}

var _ = errors.Is
