package store

import (
	"strings"
	"testing"
)

// TestUpsertSetupColumnArity pins the INSERT column list against its placeholder
// list. Two production failures came from exactly this mismatch (a SELECT list
// reused as column names, then 25 placeholders for 24 columns), so the shape is
// checked rather than trusted.
func TestUpsertSetupColumnArity(t *testing.T) {
	cols := strings.Split(strings.ReplaceAll(setupInsertColumns, "\n", " "), ",")
	open := strings.Index(upsertSetupSQL, "VALUES (")
	if open < 0 {
		t.Fatal("upsertSetupSQL has no VALUES clause")
	}
	rest := upsertSetupSQL[open+len("VALUES ("):]
	closeAt := strings.Index(rest, ")")
	if closeAt < 0 {
		t.Fatal("upsertSetupSQL has an unterminated VALUES list")
	}
	ph := strings.Split(strings.ReplaceAll(rest[:closeAt], "\n", " "), ",")
	if len(cols) != len(ph) {
		t.Fatalf("INSERT has %d columns but %d placeholders", len(cols), len(ph))
	}
	for i, p := range ph {
		want := "$" + itoa(i+1)
		if strings.TrimSpace(p) != want {
			t.Fatalf("placeholder %d is %q, want %q", i+1, strings.TrimSpace(p), want)
		}
	}
}

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}
