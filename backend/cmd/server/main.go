package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/signal-platform/backend/internal/api"
	"github.com/signal-platform/backend/internal/backtest"
	"github.com/signal-platform/backend/internal/config"
	"github.com/signal-platform/backend/internal/db"
	"github.com/signal-platform/backend/internal/exchange"
	"github.com/signal-platform/backend/internal/live"
	"github.com/signal-platform/backend/internal/store"
	"github.com/signal-platform/backend/internal/ws"
)

func main() {
	if err := run(); err != nil {
		slog.Error("server exited with error", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg := config.Load()
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("invalid configuration: %w", err)
	}

	logger := newLogger(cfg.LogLevel)
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := connectWithRetry(ctx, cfg.DatabaseURL, 20*time.Second)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := db.Migrate(ctx, pool); err != nil {
		return fmt.Errorf("run database migrations: %w", err)
	}

	st := store.New(pool)
	if err := st.FailInterruptedBacktests(ctx); err != nil {
		logger.Warn("could not close previously interrupted backtests", "error", err)
	}

	registry := exchange.NewRegistry(
		exchange.NewBinance(cfg.BinanceBaseURL, cfg.BinanceWSURL, cfg.HTTPTimeout, logger),
		exchange.NewBybit(cfg.BybitBaseURL, cfg.BybitWSURL, cfg.HTTPTimeout, logger),
		exchange.NewOKX(cfg.OKXBaseURL, cfg.OKXWSURL, cfg.HTTPTimeout, logger),
	)

	hub := ws.NewHub(logger)
	defer hub.Close()

	backtests := backtest.New(st, registry, logger, cfg.MaxBacktestCandles)
	backtests.Start(ctx, 2)
	defer backtests.Wait()

	live.Version = api.Version
	liveManager := live.New(cfg, st, registry, hub, logger)
	if cfg.LiveEnabled {
		liveManager.Start(ctx)
		defer liveManager.Wait()
	}

	server := api.New(cfg, st, registry, liveManager, backtests, hub)
	httpServer := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           server.Router(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("signal platform listening",
			"addr", httpServer.Addr,
			"live_enabled", cfg.LiveEnabled,
			"exchanges", strings.Join(registry.Codes(), ","))
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		logger.Info("shutdown requested")
	case err := <-errCh:
		return fmt.Errorf("http server: %w", err)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Warn("graceful shutdown failed", "error", err)
	}
	return nil
}

func newLogger(level string) *slog.Logger {
	var lvl slog.Level
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug":
		lvl = slog.LevelDebug
	case "warn", "warning":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: lvl}))
}

func connectWithRetry(ctx context.Context, databaseURL string, limit time.Duration) (*pgxpool.Pool, error) {
	deadline := time.Now().Add(limit)
	var lastErr error
	for attempt := 1; ; attempt++ {
		pool, err := db.Connect(ctx, databaseURL)
		if err == nil {
			return pool, nil
		}
		lastErr = err
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("connect to database: %w", lastErr)
		}
		slog.Warn("database not ready, retrying", "attempt", attempt, "error", err)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(1500 * time.Millisecond):
		}
	}
}
