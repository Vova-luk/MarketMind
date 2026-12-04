package markets

import (
	"context"
	"errors"
	"fmt"
	"time"

	"marketmind/api/internal/domain/markets"
)

var (
	ErrCandlesNotImplemented = errors.New("candle history is not connected")
	ErrCandlesUnavailable    = errors.New("candle history unavailable")
)

type CandleInterval string

const (
	FiveMinutes CandleInterval = "5m"
	OneHour     CandleInterval = "1h"
	FourHours   CandleInterval = "4h"
)

type CandleWindow struct {
	Interval CandleInterval
	From     time.Time
	To       time.Time
}

type Candle struct {
	OpenTime time.Time
	Open     string
	High     string
	Low      string
	Close    string
}

type CandlePage struct {
	Candles  []Candle
	HasOlder bool
}

type CandleSource interface {
	// GetCandles returns closed candles with open times in [From, To), sorted and unique by open time.
	// HasOlder reports whether there is available history before From.
	GetCandles(ctx context.Context, exchangeName, externalID string, window CandleWindow) (CandlePage, error)
}

func (s *Service) Candles(ctx context.Context, market markets.Key, window CandleWindow) (CandlePage, error) {
	exchange, err := s.exchanges.GetActive(ctx, market.ExchangeID)
	if err != nil {
		return CandlePage{}, err
	}
	page, err := s.candles.GetCandles(ctx, exchange.Name, market.ExternalID, window)
	if err != nil {
		return CandlePage{}, fmt.Errorf("%w: %w", ErrCandlesUnavailable, err)
	}
	return page, nil
}
