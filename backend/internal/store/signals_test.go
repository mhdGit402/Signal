package store

import (
	"strings"
	"testing"
	"time"
)

func TestBuildSignalWhereIsOptional(t *testing.T) {
	where, args := buildSignalWhere(SignalFilter{})
	if where != "1=1" || len(args) != 0 {
		t.Fatalf("empty filter should not restrict results: %q %v", where, args)
	}
}

func TestBuildSignalWhereSupportsOneSidedDateBounds(t *testing.T) {
	from := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	where, args := buildSignalWhere(SignalFilter{From: &from})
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
	where, args = buildSignalWhere(SignalFilter{To: &to})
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
		"exchange_code = $1", "symbol = $2", "timeframe = $3",
		"entry_sensitivity = $4", "exit_sensitivity = $5", "direction = $6",
		"status = ANY($7)", "extreme_time >= $8", "extreme_time <= $9",
	} {
		if !strings.Contains(where, clause) {
			t.Fatalf("missing %q in %q", clause, where)
		}
	}
	if len(args) != 9 {
		t.Fatalf("args=%d want 9", len(args))
	}
}
