package markets

import (
	"context"
	"errors"
	"fmt"
	"math"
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
	Prices         []float64
	LastCandleTime time.Time
	Interval       string
	HorizonSteps   int
}

type ForecastPoint struct {
	Timestamp time.Time `json:"timestamp"`
	P10       float64   `json:"p10"`
	P50       float64   `json:"p50"`
	P90       float64   `json:"p90"`
}

type ForecastPrediction struct {
	Model          string
	Interval       string
	LastCandleTime time.Time
	Points         []ForecastPoint
}

type Forecast struct {
	Horizon                string          `json:"horizon"`
	Interval               string          `json:"interval"`
	AsOf                   time.Time       `json:"as_of"`
	ReferencePrice         float64         `json:"reference_price"`
	PredictedPrice         float64         `json:"predicted_price"`
	PredictedChangePercent float64         `json:"predicted_change_percent"`
	QuoteAsset             string          `json:"quote_asset"`
	Model                  string          `json:"model"`
	Points                 []ForecastPoint `json:"points"`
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

	prices, err := forecastPrices(page.Candles, asOf, step)
	if err != nil {
		return Forecast{}, err
	}
	prediction, err := s.predictor.Predict(ctx, ForecastRequest{
		Prices:         prices,
		LastCandleTime: asOf,
		Interval:       interval.String(),
		HorizonSteps:   steps,
	})
	if err != nil {
		return Forecast{}, err
	}
	if prediction.Model == "" || prediction.Interval != interval.String() ||
		!prediction.LastCandleTime.Equal(asOf) || len(prediction.Points) != steps {
		return Forecast{}, fmt.Errorf("%w: unexpected forecast response", ErrForecastUnavailable)
	}
	for i, point := range prediction.Points {
		expectedTime := asOf.Add(time.Duration(i+1) * step)
		if !point.Timestamp.Equal(expectedTime) || !finite(point.P10) || !finite(point.P50) || !finite(point.P90) ||
			point.P10 > point.P50 || point.P50 > point.P90 {
			return Forecast{}, fmt.Errorf("%w: invalid forecast point", ErrForecastUnavailable)
		}
		prediction.Points[i].Timestamp = point.Timestamp.UTC()
	}
	referencePrice := prices[len(prices)-1]
	predictedPrice := prediction.Points[len(prediction.Points)-1].P50
	change := (predictedPrice/referencePrice - 1) * 100
	if !finite(change) {
		return Forecast{}, fmt.Errorf("%w: invalid predicted price change", ErrForecastUnavailable)
	}
	return Forecast{
		Horizon:                horizon,
		Interval:               interval.String(),
		AsOf:                   asOf,
		ReferencePrice:         referencePrice,
		PredictedPrice:         predictedPrice,
		PredictedChangePercent: change,
		QuoteAsset:             market.QuoteAsset,
		Model:                  prediction.Model,
		Points:                 prediction.Points,
	}, nil
}

func forecastPrices(candles []Candle, asOf time.Time, step time.Duration) ([]float64, error) {
	start := len(candles)
	expected := asOf.Add(-step)
	first := max(0, len(candles)-forecastHistoryCount)
	for start > first && candles[start-1].OpenTime.Equal(expected) {
		start--
		expected = expected.Add(-step)
	}
	if len(candles)-start < minForecastHistory {
		return nil, ErrInsufficientForecastHistory
	}
	prices := make([]float64, 0, len(candles)-start)
	for _, candle := range candles[start:] {
		price, err := strconv.ParseFloat(candle.Close, 64)
		if err != nil || !finite(price) || price <= 0 {
			return nil, fmt.Errorf("%w: invalid closing price", ErrCandlesUnavailable)
		}
		prices = append(prices, price)
	}
	return prices, nil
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
