package bybit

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

func (c *BybitClient) GetHistoricalData(ctx context.Context, query domain.CandlesQuery) ([]domain.Candle, error) {
	return c.getHistoricalData(ctx, query, nil)
}

func (c *BybitClient) ListCandlesBefore(ctx context.Context, symbol string, interval domain.CandleInterval, before time.Time, limit int) ([]domain.Candle, error) {
	var nativeInterval string
	switch interval {
	case domain.FiveMinutes, domain.OneHour, domain.FourHours:
		nativeInterval = strconv.FormatInt(int64(time.Duration(interval)/time.Minute), 10)
	case domain.OneDay:
		nativeInterval = "D"
	default:
		return nil, fmt.Errorf("unsupported Bybit candle interval: %v", interval)
	}

	query := domain.CandlesQuery{Symbol: symbol, Interval: nativeInterval, Limit: limit}
	return c.getHistoricalData(ctx, query, &before)
}

func (c *BybitClient) getHistoricalData(ctx context.Context, query domain.CandlesQuery, before *time.Time) ([]domain.Candle, error) {
	params := url.Values{
		"category": {"spot"},
		"symbol":   {query.Symbol},
		"interval": {query.Interval},
		"limit":    {strconv.Itoa(query.Limit)},
	}

	if before != nil {
		params.Set("end", strconv.FormatInt(before.UnixMilli()-1, 10))
	} else if query.StartTime != nil {
		params.Set("start", strconv.FormatInt(query.StartTime.UnixMilli(), 10))
	}

	path := "/v5/market/kline?" + params.Encode()

	var response struct {
		RetCode *int   `json:"retCode"`
		RetMsg  string `json:"retMsg"`
		Result  struct {
			List [][]string `json:"list"`
		} `json:"result"`
	}

	if err := c.get(ctx, path, func(r io.Reader) error {
		return json.NewDecoder(r).Decode(&response)
	}); err != nil {
		return nil, fmt.Errorf("get historical data: %w", err)
	}

	if response.RetCode == nil {
		return nil, fmt.Errorf("Bybit response is missing retCode")
	}
	if *response.RetCode != 0 {
		return nil, fmt.Errorf(
			"Bybit returned code %d: %s",
			*response.RetCode, response.RetMsg,
		)
	}
	if response.Result.List == nil {
		return nil, fmt.Errorf("Bybit response is missing result.list")
	}

	result := make([]domain.Candle, 0, len(response.Result.List))
	for ind, candle := range response.Result.List {
		if len(candle) < 5 {
			return nil, fmt.Errorf("candle %d: expected at least 5 fields, got %d", ind, len(candle))
		}

		timestamp, err := strconv.ParseInt(candle[0], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("decode candle %d timestamp: %w", ind, err)
		}

		item := domain.Candle{
			Time:  time.UnixMilli(timestamp).UTC(),
			Open:  candle[1],
			High:  candle[2],
			Low:   candle[3],
			Close: candle[4],
		}
		for j, value := range candle[1:5] {
			price, ok := new(big.Float).SetString(value)
			if !ok || price.IsInf() || price.Sign() <= 0 {
				return nil, fmt.Errorf("candle %d field %d: invalid price %q", ind, j+1, value)
			}
		}

		result = append(result, item)
	}

	slices.SortFunc(result, func(a, b domain.Candle) int {
		return a.Time.Compare(b.Time)
	})
	return result, nil
}
