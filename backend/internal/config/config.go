package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Warm-up sizing. These are the single, central definition of how much history
// the indicators need; every module reads them from here instead of carrying its
// own copy.
const (
	// DefaultWarmupCandles is the history fetched per stream at startup.
	DefaultWarmupCandles = 1000
	// minWarmupCandles is the smallest accepted configuration: below it the
	// HARSI open recursion and the Wilder RSI seed have not converged.
	minWarmupCandles = 200
)

type Config struct {
	Port               string
	DatabaseURL        string
	LiveEnabled        bool
	LivePollInterval   time.Duration
	LogLevel           string
	CORSOrigins        []string
	HTTPTimeout        time.Duration
	MaxBacktestCandles int
	BinanceBaseURL     string
	BybitBaseURL       string
	OKXBaseURL         string
	BinanceWSURL       string
	BybitWSURL         string
	OKXWSURL           string
	MarketStaleAfter   time.Duration
	RefreshTimeout     time.Duration
	// WarmupCandles is how many confirmed candles are fetched per stream at
	// startup purely to initialize rolling indicator state (RSI, HARSI, CT
	// volume, price EMA). Warm-up candles never reach signal generation.
	//
	// HARSI is the slowest indicator to converge: its open recursion
	// (prevOpen*smoothing + prevClose)/(smoothing+1) halves its own error on
	// every bar, so a 5-period smoothing needs ~10*log10(smoothing) bars before
	// the open is stable to display precision, and the Wilder RSI underneath
	// needs the same again. 1000 bars puts both far past that point for the
	// default settings.
	WarmupCandles int
	// SignalBoundarySkew is the clock-skew allowance subtracted from the engine
	// readiness moment when deriving the signal-generation boundary. A candle
	// that closed earlier than this before readiness does not qualify.
	SignalBoundarySkew time.Duration
	// InitialSyncTimeout bounds the startup market-data synchronization. Streams
	// that are not synchronized in time become ready on their first full cycle.
	InitialSyncTimeout time.Duration
}

func Load() Config {
	return Config{
		Port:               env("PORT", "8080"),
		DatabaseURL:        env("DATABASE_URL", "postgres://signal:signal@localhost:5432/signal?sslmode=disable"),
		LiveEnabled:        envBool("LIVE_ENABLED", true),
		LivePollInterval:   envDuration("LIVE_POLL_INTERVAL", 5*time.Second),
		LogLevel:           env("LOG_LEVEL", "info"),
		CORSOrigins:        splitCSV(env("CORS_ORIGINS", "*")),
		HTTPTimeout:        envDuration("HTTP_TIMEOUT", 20*time.Second),
		MaxBacktestCandles: envInt("MAX_BACKTEST_CANDLES", 150000),
		BinanceBaseURL:     strings.TrimRight(env("BINANCE_BASE_URL", "https://api.binance.com"), "/"),
		BybitBaseURL:       strings.TrimRight(env("BYBIT_BASE_URL", "https://api.bybit.com"), "/"),
		OKXBaseURL:         strings.TrimRight(env("OKX_BASE_URL", "https://www.okx.com"), "/"),
		BinanceWSURL:       strings.TrimRight(env("BINANCE_WS_URL", "wss://stream.binance.com:9443"), "/"),
		BybitWSURL:         strings.TrimRight(env("BYBIT_WS_URL", "wss://stream.bybit.com/v5/public/spot"), "/"),
		OKXWSURL:           strings.TrimRight(env("OKX_WS_URL", "wss://ws.okx.com:8443/ws/v5/public"), "/"),
		MarketStaleAfter:   envDuration("MARKET_STALE_AFTER", 30*time.Second),
		RefreshTimeout:     envDuration("REFRESH_TIMEOUT", 20*time.Second),
		WarmupCandles:      envInt("WARMUP_CANDLES", DefaultWarmupCandles),
		SignalBoundarySkew: envDuration("SIGNAL_BOUNDARY_SKEW", 2*time.Second),
		InitialSyncTimeout: envDuration("INITIAL_SYNC_TIMEOUT", 45*time.Second),
	}
}

func (c Config) Validate() error {
	if c.Port == "" {
		return fmt.Errorf("PORT must not be empty")
	}
	if c.DatabaseURL == "" {
		return fmt.Errorf("DATABASE_URL must not be empty")
	}
	if c.MaxBacktestCandles < 1000 {
		return fmt.Errorf("MAX_BACKTEST_CANDLES must be at least 1000")
	}
	if c.WarmupCandles < minWarmupCandles {
		return fmt.Errorf("WARMUP_CANDLES must be at least %d", minWarmupCandles)
	}
	if c.SignalBoundarySkew < 0 {
		return fmt.Errorf("SIGNAL_BOUNDARY_SKEW must not be negative")
	}
	return nil
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}

func envInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	i, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return i
}

func envDuration(key string, fallback time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return fallback
	}
	return d
}

func splitCSV(v string) []string {
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
