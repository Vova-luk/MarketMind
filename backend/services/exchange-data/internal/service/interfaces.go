package service

import (
	"context"
	"marketmind/contracts/events"
	"marketmind/exchange-data/internal/domain"
)

type PriceProvider interface {
	GetPrices(ctx context.Context, symbols []string) (*domain.Market, error)
}

type Publisher interface {
	SendPriceChecked(ctx context.Context, event events.PricesCheckedEvent) error
}

type CandleProvider interface {
	GetHistoricalData(ctx context.Context, query domain.CandlesQuery) ([]domain.Candle, error)
}
