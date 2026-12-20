package markets

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"marketmind/api/internal/domain/exchanges"
	"marketmind/api/internal/domain/subscriptions"
)

var (
	ErrInvalidForecastHorizon      = errors.New("invalid forecast horizon")
	ErrInsufficientForecastHistory = errors.New("insufficient candle history for forecast")
	ErrForecastBusy                = errors.New("forecast service is busy")
	ErrForecastUnavailable         = errors.New("forecast service unavailable")
)

const (
	forecastHistoryCount = 300
	minForecastHistory   = 128
	forecastCacheLimit   = 512
)

type ForecastRequest struct {
	Candles        []ForecastCandle
	LastCandleTime time.Time
	Interval       string
	HorizonSteps   int
}

type ForecastCandle struct {
	OpenTime time.Time
	Open     float64
	High     float64
	Low      float64
	Close    float64
}

type ForecastPrediction struct {
	Model          string
	Interval       string
	LastCandleTime time.Time
	Candles        []ForecastCandle
}

type Forecast struct {
	Horizon    string
	Interval   string
	AsOf       time.Time
	QuoteAsset string
	Model      string
	History    []Candle
	Predicted  []Candle
}

type ForecastPredictor interface {
	Predict(context.Context, ForecastRequest) (ForecastPrediction, error)
}

type cachedForecast struct {
	result    Forecast
	expiresAt time.Time
}

type ForecastService struct {
	subscriptions SubscriptionMarketReader
	candles       CandleSource
	predictor     ForecastPredictor
	timeout       time.Duration
	requests      singleflight.Group
	mu            sync.Mutex
	cache         map[string]cachedForecast
}

func NewForecastService(subscriptions SubscriptionMarketReader, candles CandleSource, predictor ForecastPredictor, timeout time.Duration) *ForecastService {
	return &ForecastService{
		subscriptions: subscriptions,
		candles:       candles,
		predictor:     predictor,
		timeout:       timeout,
		cache:         make(map[string]cachedForecast),
	}
}

func (s *ForecastService) Get(ctx context.Context, telegramUserID, subscriptionID int64, horizon string) (Forecast, error) {
	var interval CandleInterval
	var steps int
	switch horizon {
	case "1d":
		interval, steps = OneHour, 24
	case "7d":
		interval, steps = FourHours, 42
	case "30d":
		interval, steps = OneDay, 30
	default:
		return Forecast{}, ErrInvalidForecastHorizon
	}

	market, err := s.subscriptions.GetMarketReference(ctx, telegramUserID, subscriptionID)
	if err != nil {
		return Forecast{}, err
	}
	if !market.Exchange.Active {
		return Forecast{}, exchanges.ErrNotFound
	}

	step := time.Duration(interval)
	asOf := time.Now().UTC().Truncate(step)
	key := fmt.Sprintf("%q/%q/%s/%d", market.Exchange.Name, market.ExternalID, horizon, asOf.Unix())
	if result, ok := s.cached(key); ok {
		return result, nil
	}

	pending := s.requests.DoChan(key, func() (any, error) {
		if result, ok := s.cached(key); ok {
			return result, nil
		}
		requestCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.timeout)
		defer cancel()
		result, err := s.calculate(requestCtx, market, horizon, interval, steps, asOf)
		if requestCtx.Err() != nil {
			return nil, requestCtx.Err()
		}
		if err != nil {
			return nil, err
		}
		s.remember(key, result, asOf.Add(step))
		return result, nil
	})
	select {
	case <-ctx.Done():
		return Forecast{}, ctx.Err()
	case result := <-pending:
		if result.Err != nil {
			return Forecast{}, result.Err
		}
		return result.Val.(Forecast), nil
	}
}

func (s *ForecastService) calculate(ctx context.Context, market subscriptions.MarketReference, horizon string, interval CandleInterval, steps int, asOf time.Time) (Forecast, error) {
	step := time.Duration(interval)
	window := CandleWindow{
		Interval: interval,
		Start:    asOf.Add(-forecastHistoryCount * step),
		Count:    forecastHistoryCount,
	}
	page, err := s.candles.GetCandles(ctx, market.Exchange.Name, market.ExternalID, window)
	if err != nil {
		return Forecast{}, fmt.Errorf("%w: %w", ErrCandlesUnavailable, err)
	}

	history, inputs, err := forecastHistory(page.Candles, asOf, step)
	if err != nil {
		return Forecast{}, err
	}
	prediction, err := s.predictor.Predict(ctx, ForecastRequest{
		Candles:        inputs,
		LastCandleTime: asOf,
		Interval:       interval.String(),
		HorizonSteps:   steps,
	})
	if err != nil {
		return Forecast{}, err
	}
	if prediction.Model == "" || prediction.Interval != interval.String() ||
		!prediction.LastCandleTime.Equal(asOf) || len(prediction.Candles) != steps {
		return Forecast{}, fmt.Errorf("%w: unexpected forecast response", ErrForecastUnavailable)
	}
	predicted := make([]Candle, 0, steps)
	for i, candle := range prediction.Candles {
		expectedTime := asOf.Add(time.Duration(i) * step)
		if !candle.OpenTime.Equal(expectedTime) || !validOHLC(candle) {
			return Forecast{}, fmt.Errorf("%w: invalid forecast candle", ErrForecastUnavailable)
		}
		predicted = append(predicted, Candle{
			OpenTime: candle.OpenTime.UTC(),
			Open:     strconv.FormatFloat(candle.Open, 'f', -1, 64),
			High:     strconv.FormatFloat(candle.High, 'f', -1, 64),
			Low:      strconv.FormatFloat(candle.Low, 'f', -1, 64),
			Close:    strconv.FormatFloat(candle.Close, 'f', -1, 64),
		})
	}
	return Forecast{
		Horizon:    horizon,
		Interval:   interval.String(),
		AsOf:       asOf,
		QuoteAsset: market.QuoteAsset,
		Model:      prediction.Model,
		History:    slices.Clone(history[len(history)-steps:]),
		Predicted:  predicted,
	}, nil
}

func forecastHistory(candles []Candle, asOf time.Time, step time.Duration) ([]Candle, []ForecastCandle, error) {
	start := len(candles)
	expected := asOf.Add(-step)
	first := max(0, len(candles)-forecastHistoryCount)
	for start > first && candles[start-1].OpenTime.Equal(expected) {
		start--
		expected = expected.Add(-step)
	}
	if len(candles)-start < minForecastHistory {
		return nil, nil, ErrInsufficientForecastHistory
	}
	history := candles[start:]
	inputs := make([]ForecastCandle, 0, len(history))
	for _, candle := range history {
		var prices [4]float64
		for i, price := range []string{candle.Open, candle.High, candle.Low, candle.Close} {
			parsed, err := strconv.ParseFloat(price, 64)
			if err != nil {
				return nil, nil, fmt.Errorf("%w: invalid candle price", ErrCandlesUnavailable)
			}
			prices[i] = parsed
		}
		values := ForecastCandle{
			OpenTime: candle.OpenTime,
			Open:     prices[0], High: prices[1], Low: prices[2], Close: prices[3],
		}
		if !validOHLC(values) {
			return nil, nil, fmt.Errorf("%w: invalid OHLC candle", ErrCandlesUnavailable)
		}
		inputs = append(inputs, values)
	}
	return history, inputs, nil
}

func validOHLC(candle ForecastCandle) bool {
	for _, value := range []float64{candle.Open, candle.High, candle.Low, candle.Close} {
		if !finite(value) || value <= 0 {
			return false
		}
	}
	return candle.Low <= min(candle.Open, candle.Close) && candle.High >= max(candle.Open, candle.Close)
}

func finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func (s *ForecastService) cached(key string) (Forecast, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.cache[key]
	if ok && !time.Now().Before(entry.expiresAt) {
		delete(s.cache, key)
		return Forecast{}, false
	}
	return entry.result, ok
}

func (s *ForecastService) remember(key string, result Forecast, expiresAt time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if !now.Before(expiresAt) {
		return
	}
	if len(s.cache) >= forecastCacheLimit {
		for cachedKey, entry := range s.cache {
			if !now.Before(entry.expiresAt) {
				delete(s.cache, cachedKey)
			}
		}
		if len(s.cache) >= forecastCacheLimit {
			for cachedKey := range s.cache {
				delete(s.cache, cachedKey)
				break
			}
		}
	}
	s.cache[key] = cachedForecast{result: result, expiresAt: expiresAt}
}
