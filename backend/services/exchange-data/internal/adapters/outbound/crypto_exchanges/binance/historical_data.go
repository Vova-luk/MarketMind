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

	"marketmind/exchange-data/internal/adapters/outbound/crypto_exchanges/binance/dto"
	"marketmind/exchange-data/internal/domain"
)

type CandlesQuery struct {
	Symbol   string
	Interval string

	Limit int

	StartTime *time.Time
	EndTime   *time.Time
}

func (c *BinanceClient) ListCandles(ctx context.Context, query domain.CandleQuery) ([]domain.Candle, error) {
	var interval string
	switch query.Interval {
	case domain.FiveMinutes:
		interval = "5m"
	case domain.OneHour:
		interval = "1h"
	case domain.FourHours:
		interval = "4h"
	default:
		return nil, fmt.Errorf("unsupported Binance candle interval: %v", query.Interval)
	}
	end := query.To.Add(-time.Millisecond)
	rows, err := c.GetHistoricalData(ctx, CandlesQuery{
		Symbol: query.ExternalID, Interval: interval, Limit: query.Limit, StartTime: query.From, EndTime: &end,
	})
	if err != nil {
		return nil, err
	}
	candles := make([]domain.Candle, 0, len(rows))
	for _, row := range rows {
		candles = append(candles, domain.Candle{OpenTime: row.Time, Open: row.Open, High: row.High, Low: row.Low, Close: row.Close})
	}
	return candles, nil
}

func (c *BinanceClient) GetHistoricalData(ctx context.Context, query CandlesQuery) ([]dto.BinanceHistoricData, error) {
	params := url.Values{
		"symbol":   {query.Symbol},
		"interval": {query.Interval},
		"limit":    {strconv.Itoa(query.Limit)},
	}

	if query.StartTime != nil {
		params.Set("startTime", strconv.FormatInt(query.StartTime.UnixMilli(), 10))
	}
	if query.EndTime != nil {
		params.Set("endTime", strconv.FormatInt(query.EndTime.UnixMilli(), 10))
	}

	path := "/api/v3/klines?" + params.Encode()

	var response [][]json.RawMessage

	if err := c.get(ctx, path, func(body io.Reader) error {
		return json.NewDecoder(body).Decode(&response)
	}); err != nil {
		return nil, fmt.Errorf("get historical data: %w", err)
	}

	result := make([]dto.BinanceHistoricData, 0, len(response))
	for ind, candle := range response {
		if len(candle) < 5 {
			return nil, fmt.Errorf("candle %d: expected at least 5 fields, got %d", ind, len(candle))
		}

		var timestamp int64
		if err := json.Unmarshal(candle[0], &timestamp); err != nil {
			return nil, fmt.Errorf("decode candle %d timestamp: %w", ind, err)
		}

		var item dto.BinanceHistoricData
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
