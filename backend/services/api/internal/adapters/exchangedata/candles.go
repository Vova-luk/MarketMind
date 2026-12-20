package exchangedata

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	marketservice "marketmind/api/internal/service/markets"
	"marketmind/gen/go/exchangedata"
)

type Candles struct {
	client  exchangedata.MarketCandlesServiceClient
	timeout time.Duration
}

func NewCandles(client exchangedata.MarketCandlesServiceClient, timeout time.Duration) *Candles {
	return &Candles{client: client, timeout: timeout}
}

func (c *Candles) GetCandles(ctx context.Context, exchangeName, externalID string, window marketservice.CandleWindow) (marketservice.CandlePage, error) {
	var interval exchangedata.CandleInterval
	switch window.Interval {
	case marketservice.FiveMinutes:
		interval = exchangedata.CandleInterval_CANDLE_INTERVAL_5_MINUTES
	case marketservice.OneHour:
		interval = exchangedata.CandleInterval_CANDLE_INTERVAL_1_HOUR
	case marketservice.FourHours:
		interval = exchangedata.CandleInterval_CANDLE_INTERVAL_4_HOURS
	case marketservice.OneDay:
		interval = exchangedata.CandleInterval_CANDLE_INTERVAL_1_DAY
	default:
		return marketservice.CandlePage{}, fmt.Errorf("unsupported candle interval: %q", window.Interval)
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	startMS := window.Start.UnixMilli()
	response, err := c.client.GetCandles(ctx, &exchangedata.GetCandlesRequest{
		ExchangeName: exchangeName,
		ExternalId:   externalID,
		Interval:     interval,
		StartMs:      &startMS,
		CandleCount:  window.Count,
	})
	if status.Code(err) == codes.Unimplemented {
		return marketservice.CandlePage{}, fmt.Errorf("%w: %w", marketservice.ErrCandlesNotImplemented, err)
	}
	if err != nil {
		return marketservice.CandlePage{}, err
	}
	page := marketservice.CandlePage{
		Candles: make([]marketservice.Candle, 0, len(response.GetCandles())), HasOlder: response.GetHasOlder(),
	}
	for _, candle := range response.GetCandles() {
		page.Candles = append(page.Candles, marketservice.Candle{
			OpenTime: time.UnixMilli(candle.GetOpenTimeMs()).UTC(),
			Open:     candle.GetOpen(),
			High:     candle.GetHigh(),
			Low:      candle.GetLow(),
			Close:    candle.GetClose(),
		})
	}
	return page, nil
}
