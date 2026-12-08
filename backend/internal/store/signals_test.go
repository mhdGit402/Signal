package store

import (
	"strings"
	"testing"
	"time"

	"github.com/signal-platform/backend/internal/domain"
)

func TestBuildSignalWhereIsOptional(t *testing.T) {
	// The default scope is forward-only, so even an empty filter carries the
	// generation-mode predicate. Everything else stays optional.
	where, args := buildSignalWhere(SignalFilter{})
	if where != "generation_mode = $1" || len(args) != 1 || args[0] != domain.GenerationModeForward {
		t.Fatalf("default filter should restrict to forward-only signals: %q %v", where, args)
	}

	where, args = buildSignalWhere(SignalFilter{Scope: domain.SignalHistoryScopeAll})
	if where != "1=1" || len(args) != 0 {
		t.Fatalf("all-scope filter should not restrict results: %q %v", where, args)
	}
}

func TestBuildSignalWhereSupportsOneSidedDateBounds(t *testing.T) {
	from := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	where, args := buildSignalWhere(SignalFilter{Scope: domain.SignalHistoryScopeAll, From: &from})
	if !strings.Contains(where, "extreme_time >= $1") {
		t.Fatalf("from clause missing: %q", where)
	}
	if strings.Contains(where, "extreme_time <=") {
		t.Fatalf("one-sided from filter must not add a to clause: %q", where)
	}
	if len(args) != 1 || args[0] != from {
		t.Fatalf("args=%v", args)
	}

	to := from.Add(24 * time.Hour)
	where, args = buildSignalWhere(SignalFilter{Scope: domain.SignalHistoryScopeAll, To: &to})
	if !strings.Contains(where, "extreme_time <= $1") {
		t.Fatalf("to clause missing: %q", where)
	}
	if strings.Contains(where, "extreme_time >=") {
		t.Fatalf("one-sided to filter must not add a from clause: %q", where)
	}
	if len(args) != 1 || args[0] != to {
		t.Fatalf("args=%v", args)
	}
}

func TestBuildSignalWhereCombinesFilters(t *testing.T) {
	from := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	to := from.Add(48 * time.Hour)
	where, args := buildSignalWhere(SignalFilter{
		Scope:            domain.SignalHistoryScopeForward,
		Exchange:         "binance",
		Symbol:           "BTCUSDT",
		Timeframe:        "1m",
		EntrySensitivity: "high",
		ExitSensitivity:  "extreme",
		Direction:        "LONG",
		Statuses:         []string{"ACTIVE", "COMPLETED"},
		From:             &from,
		To:               &to,
	})
	for _, clause := range []string{
		"generation_mode = $1",
		"exchange_code = $2", "symbol = $3", "timeframe = $4",
		"entry_sensitivity = $5", "exit_sensitivity = $6", "direction = $7",
		"status = ANY($8)", "extreme_time >= $9", "extreme_time <= $10",
	} {
		if !strings.Contains(where, clause) {
			t.Fatalf("missing %q in %q", clause, where)
		}
	}
	if len(args) != 10 {
		t.Fatalf("args=%d want 10", len(args))
	}
}

func TestScopeWhereSeparatesLegacyFromForwardOnly(t *testing.T) {
	clause, args := ScopeWhere(domain.SignalHistoryScopeLegacy, "")
	if !strings.Contains(clause, "generation_mode IS NULL") || len(args) != 1 || args[0] != domain.GenerationModeLegacy {
		t.Fatalf("legacy scope must include pre-policy rows: %q %v", clause, args)
	}

	clause, args = ScopeWhere("session", "")
	if clause != "1=0" || len(args) != 0 {
		t.Fatalf("session scope without a session id must match nothing: %q %v", clause, args)
	}

	clause, args = ScopeWhere("session", "abc")
	if clause != "session_id = $1" || len(args) != 1 || args[0] != "abc" {
		t.Fatalf("session scope: %q %v", clause, args)
	}

	clause, _ = ScopeWhere("unknown", "")
	if clause != "1=0" {
		t.Fatalf("unknown scope must match nothing, got %q", clause)
	}
}
