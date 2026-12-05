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

	"marketmind/exchange-data/internal/adapters/outbound/crypto_exchanges/bybit/dto"
	"marketmind/exchange-data/internal/domain"
)

type CandlesQuery struct {
	Symbol   string
	Interval string

	Limit int

	Start *time.Time
	End   *time.Time
}

func (c *BybitClient) ListCandles(ctx context.Context, query domain.CandleQuery) ([]domain.Candle, error) {
	var interval string
	switch query.Interval {
	case domain.FiveMinutes, domain.OneHour, domain.FourHours:
		interval = strconv.FormatInt(int64(time.Duration(query.Interval)/time.Minute), 10)
	default:
		return nil, fmt.Errorf("unsupported Bybit candle interval: %v", query.Interval)
	}
	end := query.To.Add(-time.Millisecond)
	rows, err := c.GetHistoricData(ctx, CandlesQuery{
		Symbol: query.ExternalID, Interval: interval, Limit: query.Limit, Start: query.From, End: &end,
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

func (c *BybitClient) GetHistoricData(ctx context.Context, query CandlesQuery) ([]dto.BybitHistoricData, error) {
	params := url.Values{
		"category": {"spot"},
		"symbol":   {query.Symbol},
		"interval": {query.Interval},
		"limit":    {strconv.Itoa(query.Limit)},
	}

	if query.Start != nil {
		params.Set("start", strconv.FormatInt(query.Start.UnixMilli(), 10))
	}
	if query.End != nil {
		params.Set("end", strconv.FormatInt(query.End.UnixMilli(), 10))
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

	result := make([]dto.BybitHistoricData, 0, len(response.Result.List))
	for ind, candle := range response.Result.List {
		if len(candle) < 5 {
			return nil, fmt.Errorf("candle %d: expected at least 5 fields, got %d", ind, len(candle))
		}

		timestamp, err := strconv.ParseInt(candle[0], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("decode candle %d timestamp: %w", ind, err)
		}

		item := dto.BybitHistoricData{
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

	slices.SortFunc(result, func(a, b dto.BybitHistoricData) int {
		return a.Time.Compare(b.Time)
	})
	return result, nil
}
