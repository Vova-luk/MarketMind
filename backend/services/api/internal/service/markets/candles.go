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

type CandleInterval time.Duration

const (
	FiveMinutes CandleInterval = CandleInterval(5 * time.Minute)
	OneHour     CandleInterval = CandleInterval(time.Hour)
	FourHours   CandleInterval = CandleInterval(4 * time.Hour)
	OneDay      CandleInterval = CandleInterval(24 * time.Hour)
)

func (i CandleInterval) String() string {
	switch i {
	case FiveMinutes:
		return "5m"
	case OneHour:
		return "1h"
	case FourHours:
		return "4h"
	case OneDay:
		return "1d"
	default:
		return time.Duration(i).String()
	}
}

type CandleWindow struct {
	Interval CandleInterval
	Start    time.Time
	Count    int32
}

func (w CandleWindow) Duration() time.Duration {
	return time.Duration(w.Interval) * time.Duration(w.Count)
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
	// GetCandles returns closed candles within the window, sorted and unique by open time.
	// HasOlder reports whether there is available history before the window's start.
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
