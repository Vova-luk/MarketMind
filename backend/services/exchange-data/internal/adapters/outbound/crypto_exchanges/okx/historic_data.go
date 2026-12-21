package okx

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/url"
	"slices"
	"strconv"
	"time"

	"marketmind/exchange-data/internal/domain"
)

func (c *OKXClient) GetHistoricalData(ctx context.Context, query domain.CandlesQuery) ([]domain.Candle, error) {
	return c.getHistoricalData(ctx, query, nil)
}

func (c *OKXClient) ListCandlesBefore(ctx context.Context, symbol string, interval domain.CandleInterval, before time.Time, limit int) ([]domain.Candle, error) {
	var nativeInterval string
	switch interval {
	case domain.FiveMinutes:
		nativeInterval = "5m"
	case domain.OneHour:
		nativeInterval = "1H"
	case domain.FourHours:
		nativeInterval = "4H"
	case domain.OneDay:
		nativeInterval = "1Dutc"
	default:
		return nil, fmt.Errorf("unsupported OKX candle interval: %v", interval)
	}

	query := domain.CandlesQuery{Symbol: symbol, Interval: nativeInterval, Limit: limit}
	return c.getHistoricalData(ctx, query, &before)
}

func (c *OKXClient) getHistoricalData(ctx context.Context, query domain.CandlesQuery, before *time.Time) ([]domain.Candle, error) {
	if query.Limit < 1 || query.Limit > 300 {
		return nil, fmt.Errorf("OKX history limit must be between 1 and 300")
	}
	params := url.Values{
		"instId": {query.Symbol}, "bar": {query.Interval},
		"limit": {strconv.Itoa(query.Limit)},
	}
	if before != nil {
		params.Set("after", strconv.FormatInt(before.UnixMilli(), 10))
	} else if query.StartTime != nil {
		params.Set("before", strconv.FormatInt(query.StartTime.UnixMilli()-1, 10))
	}

	path := "/api/v5/market/history-candles?" + params.Encode()
	var response struct {
		Code    string     `json:"code"`
		Message string     `json:"msg"`
		Data    [][]string `json:"data"`
	}

	if err := c.get(ctx, path, c.historyLimiter, func(body io.Reader) error {
		return json.NewDecoder(body).Decode(&response)
	}); err != nil {
		return nil, fmt.Errorf("get historical data: %w", err)
	}
	if response.Code != "0" {
		return nil, fmt.Errorf("OKX returned code %q: %s", response.Code, response.Message)
	}
	if response.Data == nil {
		return nil, fmt.Errorf("OKX response is missing data")
	}
	candles := response.Data

	result := make([]domain.Candle, 0, len(candles))
	for i, candle := range candles {
		if len(candle) < 5 {
			return nil, fmt.Errorf("candle %d: expected at least 5 fields, got %d", i, len(candle))
		}
		timestamp, err := strconv.ParseInt(candle[0], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("decode candle %d timestamp: %w", i, err)
		}
		item := domain.Candle{
			Time: time.UnixMilli(timestamp).UTC(),
			Open: candle[1], High: candle[2], Low: candle[3], Close: candle[4],
			Unconfirmed: len(candle) > 8 && candle[8] == "0",
		}
		for j, value := range candle[1:5] {
			price, ok := new(big.Float).SetString(value)
			if !ok || price.IsInf() || price.Sign() <= 0 {
				return nil, fmt.Errorf("candle %d field %d: invalid price %q", i, j+1, value)
			}
		}
		result = append(result, item)
	}
	slices.SortFunc(result, func(a, b domain.Candle) int { return a.Time.Compare(b.Time) })
	return result, nil
}
