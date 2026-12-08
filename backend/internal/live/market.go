package live

import (
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/signal-platform/backend/internal/domain"
)

// MarketStore is the single authoritative latest-price source per symbol. All
// streams for the same exchange+symbol read the same entry, which keeps the
// Price Action panel, the Engine State panel, unrealised PnL and exit
// evaluation numerically identical.
type MarketStore struct {
	mu         sync.RWMutex
	prices     map[string]domain.MarketPriceSnapshot
	staleAfter time.Duration
	seq        int64
}

func marketKey(exchange, symbol string) string { return exchange + "|" + symbol }

func NewMarketStore(staleAfter time.Duration) *MarketStore {
	if staleAfter <= 0 {
		staleAfter = 30 * time.Second
	}
	return &MarketStore{prices: map[string]domain.MarketPriceSnapshot{}, staleAfter: staleAfter}
}

func (m *MarketStore) restore(rows []domain.MarketPriceSnapshot) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, row := range rows {
		if row.Price <= 0 {
			continue
		}
		row.Connected = false
		row.ConnectionStatus = "restored"
		m.prices[marketKey(row.Exchange, row.Symbol)] = row
		if row.Sequence > m.seq {
			m.seq = row.Sequence
		}
	}
}

// ApplyPrice merges a real-time price update. Updates whose exchange timestamp
// is older than (or equal to) the last accepted event are ignored, which makes
// duplicate and out-of-order WebSocket deliveries harmless.
func (m *MarketStore) ApplyPrice(exchange, symbol string, price float64, at time.Time, source string) (domain.MarketPriceSnapshot, bool) {
	if price <= 0 {
		return domain.MarketPriceSnapshot{}, false
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	at = at.UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	key := marketKey(exchange, symbol)
	current, ok := m.prices[key]
	if ok && !current.LastEventAt.IsZero() {
		if at.Before(current.LastEventAt) {
			return current, false
		}
		if at.Equal(current.LastEventAt) && price == current.Price {
			return current, false
		}
	}
	m.seq++
	updated := domain.MarketPriceSnapshot{
		Exchange:         exchange,
		Symbol:           symbol,
		Price:            price,
		Change24hPct:     current.Change24hPct,
		High24h:          current.High24h,
		Low24h:           current.Low24h,
		Volume24h:        current.Volume24h,
		MarketTime:       at,
		Source:           source,
		Sequence:         m.seq,
		Connected:        true,
		ConnectionStatus: "live",
		LastEventAt:      at,
		UpdateID:         fmt.Sprintf("%s-%d", marketKey(exchange, symbol), m.seq),
		UpdatedAt:        time.Now().UTC(),
	}
	m.prices[key] = updated
	return updated, true
}

// ApplyTicker merges a REST ticker snapshot. It is used for bootstrap, manual
// refresh and as a fallback while the WebSocket is reconnecting.
func (m *MarketStore) ApplyTicker(t domain.Ticker, source string) (domain.MarketPriceSnapshot, bool) {
	if t.Price <= 0 {
		return domain.MarketPriceSnapshot{}, false
	}
	at := t.Time.UTC()
	if at.IsZero() {
		at = time.Now().UTC()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := marketKey(t.Exchange, t.Symbol)
	current, ok := m.prices[key]
	if ok && !current.LastEventAt.IsZero() && at.Before(current.LastEventAt) {
		return current, false
	}
	m.seq++
	updated := domain.MarketPriceSnapshot{
		Exchange:         t.Exchange,
		Symbol:           t.Symbol,
		Price:            t.Price,
		Change24hPct:     t.Change24hPct,
		High24h:          t.High24h,
		Low24h:           t.Low24h,
		Volume24h:        t.Volume24h,
		MarketTime:       at,
		Source:           source,
		Sequence:         m.seq,
		Connected:        current.Connected,
		ConnectionStatus: current.ConnectionStatus,
		LastEventAt:      at,
		UpdateID:         fmt.Sprintf("%s-%d", key, m.seq),
		UpdatedAt:        time.Now().UTC(),
	}
	if updated.ConnectionStatus == "" {
		updated.ConnectionStatus = "rest"
	}
	m.prices[key] = updated
	return updated, true
}

// ApplyTickerStats refreshes the rolling 24h statistics without touching the
// authoritative price, market time, sequence or update id. It is used while a
// live WebSocket price is flowing so a slower REST ticker cannot overwrite a
// newer trade.
func (m *MarketStore) ApplyTickerStats(t domain.Ticker) bool {
	if t.Price <= 0 {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := marketKey(t.Exchange, t.Symbol)
	current, ok := m.prices[key]
	if !ok || current.Price <= 0 {
		return false
	}
	current.Change24hPct = t.Change24hPct
	current.High24h = t.High24h
	current.Low24h = t.Low24h
	current.Volume24h = t.Volume24h
	current.UpdatedAt = time.Now().UTC()
	m.prices[key] = current
	return true
}

func (m *MarketStore) SetConnection(exchange, symbol string, connected bool, status string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := marketKey(exchange, symbol)
	current := m.prices[key]
	current.Exchange = exchange
	current.Symbol = symbol
	current.Connected = connected
	current.ConnectionStatus = status
	current.UpdatedAt = time.Now().UTC()
	m.prices[key] = current
}

func (m *MarketStore) Get(exchange, symbol string) (domain.MarketPriceSnapshot, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	row, ok := m.prices[marketKey(exchange, symbol)]
	return row, ok
}

func (m *MarketStore) IsStale(row domain.MarketPriceSnapshot) bool {
	if row.LastEventAt.IsZero() {
		return true
	}
	return time.Since(row.LastEventAt) > m.staleAfter
}

func (m *MarketStore) All() []domain.MarketPriceSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.MarketPriceSnapshot, 0, len(m.prices))
	for _, row := range m.prices {
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Exchange != out[j].Exchange {
			return out[i].Exchange < out[j].Exchange
		}
		return out[i].Symbol < out[j].Symbol
	})
	return out
}
