package live

import (
	"testing"
	"time"

	"github.com/signal-platform/backend/internal/domain"
)

func TestMarketStoreRejectsDuplicateAndOutOfOrderPrices(t *testing.T) {
	store := NewMarketStore(30 * time.Second)
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

	first, changed := store.ApplyPrice("binance", "BTCUSDT", 100, base, "websocket")
	if !changed || first.Price != 100 || first.UpdateID == "" {
		t.Fatalf("first price not applied: %+v", first)
	}

	// Out-of-order update is ignored and the canonical row is unchanged.
	row, changed := store.ApplyPrice("binance", "BTCUSDT", 99, base.Add(-time.Second), "websocket")
	if changed {
		t.Fatal("older price must be rejected")
	}
	if row.Price != 100 || row.UpdateID != first.UpdateID {
		t.Fatalf("older price mutated state: %+v", row)
	}

	// Exact duplicate is idempotent.
	row, changed = store.ApplyPrice("binance", "BTCUSDT", 100, base, "websocket")
	if changed {
		t.Fatal("duplicate price must be rejected")
	}
	if row.UpdateID != first.UpdateID {
		t.Fatalf("duplicate changed update id: %s != %s", row.UpdateID, first.UpdateID)
	}

	// A newer timestamp is accepted and bumps the monotonic sequence/update id.
	row, changed = store.ApplyPrice("binance", "BTCUSDT", 101, base.Add(time.Second), "websocket")
	if !changed || row.Price != 101 {
		t.Fatalf("newer price not applied: %+v", row)
	}
	if row.Sequence <= first.Sequence || row.UpdateID == first.UpdateID {
		t.Fatalf("update id did not advance: %+v", row)
	}
}

func TestMarketStoreTickerStatsDoNotOverwriteLivePrice(t *testing.T) {
	store := NewMarketStore(30 * time.Second)
	base := time.Now().UTC()
	live, _ := store.ApplyPrice("binance", "BTCUSDT", 100, base, "websocket")

	stats := domain.Ticker{
		Exchange: "binance", Symbol: "BTCUSDT", Price: 50,
		Change24hPct: 1.5, High24h: 120, Low24h: 80, Volume24h: 1234, Time: base.Add(-time.Minute),
	}
	if !store.ApplyTickerStats(stats) {
		t.Fatal("stats should merge into an existing row")
	}
	row, ok := store.Get("binance", "BTCUSDT")
	if !ok {
		t.Fatal("row missing")
	}
	if row.Price != live.Price {
		t.Fatalf("stats overwrote authoritative price: %v", row.Price)
	}
	if row.UpdateID != live.UpdateID || row.Sequence != live.Sequence {
		t.Fatalf("stats changed identity: %+v", row)
	}
	if row.High24h != 120 || row.Change24hPct != 1.5 || row.Volume24h != 1234 {
		t.Fatalf("stats not applied: %+v", row)
	}
}

func TestMarketStoreRESTFallbackDoesNotRegressNewerPrice(t *testing.T) {
	store := NewMarketStore(30 * time.Second)
	base := time.Now().UTC()
	if _, changed := store.ApplyPrice("binance", "BTCUSDT", 100, base, "websocket"); !changed {
		t.Fatal("seed price missing")
	}
	ticker := domain.Ticker{
		Exchange: "binance", Symbol: "BTCUSDT", Price: 50, Time: base.Add(-time.Minute),
	}
	if _, changed := store.ApplyTicker(ticker, "rest"); changed {
		t.Fatal("older REST ticker must not replace a newer live price")
	}
	row, _ := store.Get("binance", "BTCUSDT")
	if row.Price != 100 {
		t.Fatalf("price regressed to %v", row.Price)
	}
}

func TestMarketStoreConnectionAndStaleness(t *testing.T) {
	store := NewMarketStore(time.Second)
	row := domain.MarketPriceSnapshot{
		Exchange: "binance", Symbol: "BTCUSDT", Price: 100,
		LastEventAt: time.Now().Add(-5 * time.Second),
	}
	store.restore([]domain.MarketPriceSnapshot{row})
	restored, ok := store.Get("binance", "BTCUSDT")
	if !ok || restored.Connected || restored.ConnectionStatus != "restored" {
		t.Fatalf("restore state unexpected: %+v", restored)
	}
	if !store.IsStale(restored) {
		t.Fatal("restored row with old event time should be stale")
	}

	store.SetConnection("binance", "BTCUSDT", true, "live")
	live, _ := store.Get("binance", "BTCUSDT")
	if !live.Connected || live.ConnectionStatus != "live" {
		t.Fatalf("connection status not updated: %+v", live)
	}
	if !store.IsStale(live) {
		t.Fatal("connection changes must not fake a fresh market event")
	}
	if _, changed := store.ApplyPrice("binance", "BTCUSDT", 101, time.Now(), "websocket"); !changed {
		t.Fatal("fresh event should be accepted")
	}
	fresh, _ := store.Get("binance", "BTCUSDT")
	if store.IsStale(fresh) {
		t.Fatal("fresh event should clear staleness")
	}
}
