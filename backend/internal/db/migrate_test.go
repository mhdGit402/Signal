package db

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestMigrateIsIdempotent is an opt-in integration test. Run it against a
// throwaway Postgres instance by setting TEST_DATABASE_URL, for example:
//
//	TEST_DATABASE_URL=postgres://signal:signal@localhost:55432/signal?sslmode=disable
func TestMigrateIsIdempotent(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to run the migration integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, err := Connect(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer pool.Close()

	// Applying twice must be a no-op the second time and must not error on
	// already-renamed columns or existing tables.
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("first migrate: %v", err)
	}
	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("second migrate: %v", err)
	}

	checks := []struct {
		name  string
		query string
	}{
		{"algorithm_configs.entry_sensitivity", `SELECT entry_sensitivity FROM algorithm_configs LIMIT 1`},
		{"algorithm_configs.exit_sensitivity", `SELECT exit_sensitivity FROM algorithm_configs LIMIT 1`},
		{"signals.entry_sensitivity", `SELECT entry_sensitivity FROM signals LIMIT 1`},
		{"signals.exit_sensitivity", `SELECT exit_sensitivity FROM signals LIMIT 1`},
		{"signals.exit_reason", `SELECT exit_reason FROM signals LIMIT 1`},
		{"backtests.exit_sensitivity", `SELECT exit_sensitivity FROM backtests LIMIT 1`},
		{"backtests.capital_mode", `SELECT capital_mode FROM backtests LIMIT 1`},
		{"backtest_trades.exit_sensitivity", `SELECT exit_sensitivity FROM backtest_trades LIMIT 1`},
		{"backtest_trades.liquidated", `SELECT liquidated FROM backtest_trades LIMIT 1`},
		{"market_prices", `SELECT exchange_code, symbol, price, sequence FROM market_prices LIMIT 1`},
		{"signals.session_id", `SELECT session_id, generation_mode, generated_at, source_event_time FROM signals LIMIT 1`},
		{"engine_sessions", `SELECT session_id, started_at, ready_at, signal_start_at, status FROM engine_sessions LIMIT 1`},
	}
	for _, check := range checks {
		rows, err := pool.Query(ctx, check.query)
		if err != nil {
			t.Fatalf("%s: %v", check.name, err)
		}
		rows.Close()
	}
}

// TestMigratePreservesExistingV1Data simulates an upgrade of a populated V1
// database. It is destructive to the target schema and therefore only runs
// when TEST_DATABASE_URL points at a throwaway instance.
func TestMigratePreservesExistingV1Data(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to run the migration integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, err := Connect(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer pool.Close()

	if _, err := pool.Exec(ctx, `DROP SCHEMA public CASCADE`); err != nil {
		t.Fatalf("drop schema: %v", err)
	}
	if _, err := pool.Exec(ctx, `CREATE SCHEMA public`); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	if _, err := pool.Exec(ctx, `CREATE TABLE schema_migrations (
		version TEXT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW())`); err != nil {
		t.Fatalf("create schema_migrations: %v", err)
	}
	initSQL, err := migrationFiles.ReadFile("migrations/001_init.sql")
	if err != nil {
		t.Fatalf("read 001: %v", err)
	}
	for _, statement := range splitStatements(string(initSQL)) {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatalf("apply 001: %v", err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO schema_migrations(version) VALUES('001_init.sql')`); err != nil {
		t.Fatalf("record 001: %v", err)
	}

	// Populate a representative V1 dataset with the old `sensitivity` column.
	upgradeID := "99999999-9999-9999-9999-999999999999"
	if _, err := pool.Exec(ctx, `UPDATE algorithm_configs SET sensitivity='high'`); err != nil {
		t.Fatalf("seed config: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO signals
		(id, exchange_code, symbol, timeframe, sensitivity, direction, status, state, extreme_zone,
		 extreme_time, rsi_length, open_smoothing, ct_ma_length, upper_band, upper_extreme, lower_band, lower_extreme)
		VALUES ($1,'binance','BTCUSDT','1m','high','LONG','COMPLETED','COMPLETED','NEGATIVE',
		 NOW() - INTERVAL '1 hour',10,5,30,20,30,-20,-30)`, upgradeID); err != nil {
		t.Fatalf("seed signal: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO backtests
		(id, exchange_code, symbol, timeframe, sensitivity, start_time, end_time, initial_capital,
		 leverage, fee_rate, rsi_length, open_smoothing, ct_ma_length, config_snapshot)
		VALUES ('88888888-8888-8888-8888-888888888888','binance','BTCUSDT','1m','high',
		 NOW() - INTERVAL '2 hours', NOW() - INTERVAL '1 hour', 1000, 2, 0.001, 10, 5, 30, '{}'::jsonb)`); err != nil {
		t.Fatalf("seed backtest: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO backtest_trades
		(backtest_id, seq, direction, entry_price, exit_price, entry_time, exit_time, quantity,
		 margin, notional, leverage, fees, gross_pnl, net_pnl, pnl_pct, initial_capital, final_capital)
		VALUES ('88888888-8888-8888-8888-888888888888',1,'LONG',100,110,NOW() - INTERVAL '2 hours',
		 NOW() - INTERVAL '1 hour',10,1000,2000,2,1,100,99,9.9,1000,1099)`); err != nil {
		t.Fatalf("seed trade: %v", err)
	}

	if err := Migrate(ctx, pool); err != nil {
		t.Fatalf("upgrade migrate: %v", err)
	}

	var entry string
	if err := pool.QueryRow(ctx, `SELECT entry_sensitivity FROM algorithm_configs WHERE scope='live'`).Scan(&entry); err != nil {
		t.Fatalf("read config: %v", err)
	}
	if entry != "high" {
		t.Fatalf("config entry sensitivity=%q want high", entry)
	}
	var signalEntry, signalExit string
	if err := pool.QueryRow(ctx, `SELECT entry_sensitivity, exit_sensitivity FROM signals WHERE id=$1`, upgradeID).
		Scan(&signalEntry, &signalExit); err != nil {
		t.Fatalf("read signal: %v", err)
	}
	if signalEntry != "high" || signalExit != "regular" {
		t.Fatalf("signal sensitivities entry=%q exit=%q", signalEntry, signalExit)
	}
	var btEntry, btExit, capitalMode string
	if err := pool.QueryRow(ctx, `SELECT entry_sensitivity, exit_sensitivity, capital_mode FROM backtests
		WHERE id='88888888-8888-8888-8888-888888888888'`).Scan(&btEntry, &btExit, &capitalMode); err != nil {
		t.Fatalf("read backtest: %v", err)
	}
	if btEntry != "high" || btExit != "regular" || capitalMode != "compound" {
		t.Fatalf("backtest migration entry=%q exit=%q mode=%q", btEntry, btExit, capitalMode)
	}
	var tradeExit string
	var liquidated bool
	if err := pool.QueryRow(ctx, `SELECT exit_sensitivity, liquidated FROM backtest_trades WHERE seq=1`).
		Scan(&tradeExit, &liquidated); err != nil {
		t.Fatalf("read trade: %v", err)
	}
	if tradeExit != "regular" || liquidated {
		t.Fatalf("trade migration exit=%q liquidated=%v", tradeExit, liquidated)
	}
	// Forward-only upgrade: the pre-existing signal is preserved, classified as
	// legacy and left without a session, so it can never be presented as a
	// signal generated after a signal-generation boundary.
	var legacyMode string
	var legacySession *string
	if err := pool.QueryRow(ctx, `SELECT generation_mode, session_id FROM signals WHERE id=$1`, upgradeID).
		Scan(&legacyMode, &legacySession); err != nil {
		t.Fatalf("read legacy signal: %v", err)
	}
	if legacyMode != "legacy" {
		t.Fatalf("pre-existing signal must be classified as legacy, got %q", legacyMode)
	}
	if legacySession != nil {
		t.Fatalf("pre-existing signal must not claim a session, got %v", *legacySession)
	}

	var preset []byte
	if err := pool.QueryRow(ctx, `SELECT config FROM backtest_configs WHERE is_default`).Scan(&preset); err != nil {
		t.Fatalf("read preset: %v", err)
	}
	if !containsAll(string(preset), `"entrySensitivity"`, `"exitSensitivity"`, `"capitalMode"`) {
		t.Fatalf("preset was not normalised: %s", preset)
	}
}

func containsAll(s string, parts ...string) bool {
	for _, part := range parts {
		if !strings.Contains(s, part) {
			return false
		}
	}
	return true
}
