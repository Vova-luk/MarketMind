package markets

import (
	"context"
	"errors"
	"fmt"
	"time"

	"marketmind/api/internal/domain/exchanges"
	"marketmind/api/internal/domain/subscriptions"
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

type SubscriptionMarketReader interface {
	GetMarketReference(ctx context.Context, telegramUserID, subscriptionID int64) (subscriptions.MarketReference, error)
}

type CandleService struct {
	subscriptions SubscriptionMarketReader
	candles       CandleSource
}

func NewCandleService(subscriptions SubscriptionMarketReader, candles CandleSource) *CandleService {
	return &CandleService{subscriptions: subscriptions, candles: candles}
}

func (s *CandleService) Get(ctx context.Context, telegramUserID, subscriptionID int64, window CandleWindow) (CandlePage, error) {
	market, err := s.subscriptions.GetMarketReference(ctx, telegramUserID, subscriptionID)
	if err != nil {
		return CandlePage{}, err
	}
	if !market.Exchange.Active {
		return CandlePage{}, exchanges.ErrNotFound
	}
	page, err := s.candles.GetCandles(ctx, market.Exchange.Name, market.ExternalID, window)
	if err != nil {
		return CandlePage{}, fmt.Errorf("%w: %w", ErrCandlesUnavailable, err)
	}
	return page, nil
}
