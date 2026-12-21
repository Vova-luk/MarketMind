package binance

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/url"
	"strconv"
	"time"

	"marketmind/exchange-data/internal/domain"
)

const historicalDataWeight = 2

func (c *BinanceClient) GetHistoricalData(ctx context.Context, query domain.CandlesQuery) ([]domain.Candle, error) {
	return c.getHistoricalData(ctx, query, nil)
}

func (c *BinanceClient) ListCandlesBefore(ctx context.Context, symbol string, interval domain.CandleInterval, before time.Time, limit int) ([]domain.Candle, error) {
	var nativeInterval string
	switch interval {
	case domain.FiveMinutes:
		nativeInterval = "5m"
	case domain.OneHour:
		nativeInterval = "1h"
	case domain.FourHours:
		nativeInterval = "4h"
	case domain.OneDay:
		nativeInterval = "1d"
	default:
		return nil, fmt.Errorf("unsupported Binance candle interval: %v", interval)
	}

	query := domain.CandlesQuery{Symbol: symbol, Interval: nativeInterval, Limit: limit}
	return c.getHistoricalData(ctx, query, &before)
}

func (c *BinanceClient) getHistoricalData(ctx context.Context, query domain.CandlesQuery, before *time.Time) ([]domain.Candle, error) {
	params := url.Values{
		"symbol":   {query.Symbol},
		"interval": {query.Interval},
		"limit":    {strconv.Itoa(query.Limit)},
	}

	if before != nil {
		params.Set("endTime", strconv.FormatInt(before.UnixMilli()-1, 10))
	} else if query.StartTime != nil {
		params.Set("startTime", strconv.FormatInt(query.StartTime.UnixMilli(), 10))
	}

	path := "/api/v3/klines?" + params.Encode()

	var response [][]json.RawMessage

	if err := c.get(ctx, path, historicalDataWeight, func(body io.Reader) error {
		return json.NewDecoder(body).Decode(&response)
	}); err != nil {
		return nil, fmt.Errorf("get historical data: %w", err)
	}

	result := make([]domain.Candle, 0, len(response))
	for ind, candle := range response {
		if len(candle) < 5 {
			return nil, fmt.Errorf("candle %d: expected at least 5 fields, got %d", ind, len(candle))
		}

		var timestamp int64
		if err := json.Unmarshal(candle[0], &timestamp); err != nil {
			return nil, fmt.Errorf("decode candle %d timestamp: %w", ind, err)
		}

		var item domain.Candle
		for j, target := range []*string{&item.Open, &item.High, &item.Low, &item.Close} {
			if err := json.Unmarshal(candle[j+1], target); err != nil {
				return nil, fmt.Errorf(
					"decode candle %d field %d: %w", ind, j+1, err,
				)
			}

			price, ok := new(big.Float).SetString(*target)
			if !ok || price.IsInf() || price.Sign() <= 0 {
				return nil, fmt.Errorf("candle %d field %d: invalid price %q", ind, j+1, *target)
			}
		}

		item.Time = time.UnixMilli(timestamp).UTC()

		result = append(result, item)
	}

	return result, nil
}
