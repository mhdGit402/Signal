package store

import (
	"context"

	"github.com/signal-platform/backend/internal/domain"
)

// SaveMarketPrices upserts authoritative price state. The WHERE clause makes
// the write monotonic: a delayed REST/WebSocket update with a lower sequence
// number can never overwrite newer state.
func (s *Store) SaveMarketPrices(ctx context.Context, prices []domain.MarketPriceSnapshot) error {
	if len(prices) == 0 {
		return nil
	}
	for _, p := range prices {
		_, err := s.pool.Exec(ctx, `INSERT INTO market_prices
			(exchange_code, symbol, price, change_24h_pct, high_24h, low_24h, volume_24h,
			 market_time, source, sequence, connected, connection_status, last_event_at, update_id, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,NOW())
			ON CONFLICT (exchange_code, symbol) DO UPDATE SET
				price=EXCLUDED.price, change_24h_pct=EXCLUDED.change_24h_pct, high_24h=EXCLUDED.high_24h,
				low_24h=EXCLUDED.low_24h, volume_24h=EXCLUDED.volume_24h, market_time=EXCLUDED.market_time,
				source=EXCLUDED.source, sequence=EXCLUDED.sequence, connected=EXCLUDED.connected,
				connection_status=EXCLUDED.connection_status, last_event_at=EXCLUDED.last_event_at,
				update_id=EXCLUDED.update_id, updated_at=NOW()
			WHERE market_prices.sequence <= EXCLUDED.sequence`,
			p.Exchange, p.Symbol, p.Price, p.Change24hPct, p.High24h, p.Low24h, p.Volume24h,
			p.MarketTime, p.Source, p.Sequence, p.Connected, p.ConnectionStatus, p.LastEventAt, p.UpdateID)
		if err != nil {
			return err
		}
	}
	return nil
}

// LoadMarketPrices restores the last persisted authoritative price per symbol.
func (s *Store) LoadMarketPrices(ctx context.Context) ([]domain.MarketPriceSnapshot, error) {
	rows, err := s.pool.Query(ctx, `SELECT exchange_code, symbol, price, change_24h_pct, high_24h, low_24h,
		volume_24h, COALESCE(market_time, NOW()), source, sequence, connected, connection_status,
		COALESCE(last_event_at, NOW()), update_id, updated_at FROM market_prices`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.MarketPriceSnapshot
	for rows.Next() {
		var p domain.MarketPriceSnapshot
		if err := rows.Scan(&p.Exchange, &p.Symbol, &p.Price, &p.Change24hPct, &p.High24h, &p.Low24h,
			&p.Volume24h, &p.MarketTime, &p.Source, &p.Sequence, &p.Connected, &p.ConnectionStatus,
			&p.LastEventAt, &p.UpdateID, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
