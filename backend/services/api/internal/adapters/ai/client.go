package ai

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"marketmind/api/internal/service/markets"
	aipb "marketmind/gen/go/ai"
)

type Client struct {
	client  aipb.ForecastServiceClient
	timeout time.Duration
}

func NewClient(client aipb.ForecastServiceClient, timeout time.Duration) *Client {
	return &Client{client: client, timeout: timeout}
}

func (c *Client) Predict(ctx context.Context, payload markets.ForecastRequest) (markets.ForecastPrediction, error) {
	var interval aipb.CandleInterval
	switch payload.Interval {
	case "5m":
		interval = aipb.CandleInterval_CANDLE_INTERVAL_5_MINUTES
	case "1h":
		interval = aipb.CandleInterval_CANDLE_INTERVAL_1_HOUR
	case "4h":
		interval = aipb.CandleInterval_CANDLE_INTERVAL_4_HOURS
	case "1d":
		interval = aipb.CandleInterval_CANDLE_INTERVAL_1_DAY
	default:
		return markets.ForecastPrediction{}, fmt.Errorf("unsupported forecast interval: %q", payload.Interval)
	}

	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	candles := make([]*aipb.Candle, 0, len(payload.Candles))
	for _, candle := range payload.Candles {
		candles = append(candles, &aipb.Candle{
			OpenTime: timestamppb.New(candle.OpenTime),
			Open:     candle.Open,
			High:     candle.High,
			Low:      candle.Low,
			Close:    candle.Close,
		})
	}
	response, err := c.client.PredictCandles(ctx, &aipb.PredictCandlesRequest{
		Candles:        candles,
		LastCandleTime: timestamppb.New(payload.LastCandleTime),
		Interval:       interval,
		HorizonSteps:   int32(payload.HorizonSteps),
	})
	switch status.Code(err) {
	case codes.ResourceExhausted:
		return markets.ForecastPrediction{}, markets.ErrForecastBusy
	case codes.DeadlineExceeded:
		return markets.ForecastPrediction{}, fmt.Errorf("%w: %w", markets.ErrForecastUnavailable, context.DeadlineExceeded)
	case codes.Canceled:
		if ctx.Err() != nil {
			return markets.ForecastPrediction{}, ctx.Err()
		}
	}
	if err != nil {
		return markets.ForecastPrediction{}, fmt.Errorf("%w: %w", markets.ErrForecastUnavailable, err)
	}

	if response.GetInterval() != interval || response.GetLastCandleTime().CheckValid() != nil {
		return markets.ForecastPrediction{}, fmt.Errorf("%w: invalid response interval or timestamp", markets.ErrForecastUnavailable)
	}
	result := markets.ForecastPrediction{
		Model:          response.GetModel(),
		Interval:       payload.Interval,
		LastCandleTime: response.GetLastCandleTime().AsTime(),
		Candles:        make([]markets.ForecastCandle, 0, len(response.GetCandles())),
	}
	for _, candle := range response.GetCandles() {
		if candle.GetOpenTime().CheckValid() != nil {
			return markets.ForecastPrediction{}, fmt.Errorf("%w: invalid forecast timestamp", markets.ErrForecastUnavailable)
		}
		result.Candles = append(result.Candles, markets.ForecastCandle{
			OpenTime: candle.GetOpenTime().AsTime(),
			Open:     candle.GetOpen(),
			High:     candle.GetHigh(),
			Low:      candle.GetLow(),
			Close:    candle.GetClose(),
		})
	}
	return result, nil
}
