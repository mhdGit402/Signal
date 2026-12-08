package api

import (
	"context"
	_ "embed"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/signal-platform/backend/internal/backtest"
	"github.com/signal-platform/backend/internal/config"
	"github.com/signal-platform/backend/internal/db"
	"github.com/signal-platform/backend/internal/exchange"
	"github.com/signal-platform/backend/internal/live"
	"github.com/signal-platform/backend/internal/store"
	"github.com/signal-platform/backend/internal/ws"
)

const Version = "1.3.0"

//go:embed openapi.yaml
var openapiSpec []byte

type Server struct {
	cfg       config.Config
	store     *store.Store
	registry  *exchange.Registry
	live      *live.Manager
	backtests *backtest.Engine
	hub       *ws.Hub
}

func New(cfg config.Config, st *store.Store, registry *exchange.Registry, liveManager *live.Manager, backtests *backtest.Engine, hub *ws.Hub) *Server {
	return &Server{cfg: cfg, store: st, registry: registry, live: liveManager, backtests: backtests, hub: hub}
}

func (s *Server) Router() *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(s.requestLogger())
	r.Use(s.cors())

	r.GET("/api/v1/health", s.health)
	r.GET("/api/v1/openapi.yaml", s.serveOpenAPI)
	r.GET("/docs", s.docs)

	v1 := r.Group("/api/v1")
	v1.GET("/exchanges", s.listExchanges)
	v1.PATCH("/exchanges/:code", s.patchExchange)
	v1.GET("/markets", s.listMarkets)
	v1.GET("/candles", s.getCandles)

	v1.GET("/algorithm/config", s.getLiveConfig)
	v1.PUT("/algorithm/config", s.putLiveConfig)

	v1.GET("/live/status", s.getLiveStatus)
	v1.GET("/live/session", s.liveSession)
	v1.GET("/live/snapshots", s.getLiveSnapshots)
	v1.GET("/live/markets", s.getMarketPrices)
	v1.POST("/live/refresh", s.refreshLive)

	v1.GET("/signals/history", s.signalHistoryInfo)
	v1.GET("/signals", s.listSignals)
	v1.GET("/signals/summary", s.summarizeSignals)
	v1.GET("/signals/active", s.listActiveSignals)
	v1.GET("/signals/:id", s.getSignal)

	v1.GET("/backtests/config", s.getBacktestPreset)
	v1.PUT("/backtests/config", s.putBacktestPreset)
	v1.POST("/backtests", s.createBacktest)
	v1.GET("/backtests", s.listBacktests)
	v1.GET("/backtests/:id", s.getBacktest)
	v1.GET("/backtests/:id/trades", s.listBacktestTrades)
	v1.DELETE("/backtests/:id", s.deleteBacktest)

	r.GET("/ws/v1/signals", gin.WrapH(http.HandlerFunc(s.hub.ServeWS)))
	r.NoRoute(func(c *gin.Context) { fail(c, http.StatusNotFound, "route not found") })
	return r
}

func (s *Server) health(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()
	dbStatus := "up"
	statusCode := http.StatusOK
	if err := db.Ping(ctx, s.store.Pool()); err != nil {
		dbStatus = "down"
		statusCode = http.StatusServiceUnavailable
	}
	snapshots := s.live.Snapshots()
	cfg, cfgLoaded := s.live.Config()
	c.JSON(statusCode, gin.H{
		"status":           map[bool]string{true: "ok", false: "degraded"}[dbStatus == "up"],
		"version":          Version,
		"database":         dbStatus,
		"time":             time.Now().UTC(),
		"liveStreams":      len(snapshots),
		"liveConfigLoaded": cfgLoaded,
		"liveConfig":       cfg,
	})
}

func (s *Server) serveOpenAPI(c *gin.Context) {
	c.Data(http.StatusOK, "application/yaml; charset=utf-8", openapiSpec)
}

const docsHTML = `<!doctype html>
<html>
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>Signal Platform API</title>
  <link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui.css" />
  <style>body{margin:0;background:#0f172a}#swagger-ui{background:#fff}</style>
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5/swagger-ui-bundle.js"></script>
  <script>
    window.ui = SwaggerUIBundle({ url: '/api/v1/openapi.yaml', dom_id: '#swagger-ui', deepLinking: true });
  </script>
</body>
</html>`

func (s *Server) docs(c *gin.Context) {
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(docsHTML))
}
