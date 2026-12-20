package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"marketmind/exchange-data/internal/domain"
)

const maxCandleIntervals = 300

var ErrInvalidCandleQuery = errors.New("invalid candle query")

type CandleHistoryProvider interface {
	// ListCandlesBefore returns the most recent candles with open times strictly before the cursor.
	ListCandlesBefore(ctx context.Context, symbol string, interval domain.CandleInterval, before time.Time, limit int) ([]domain.Candle, error)
}

type CandleService struct {
	exchanges map[string]CandleHistoryProvider
}

func NewCandleService(exchanges map[string]CandleHistoryProvider) *CandleService {
	return &CandleService{exchanges: exchanges}
}

type CandleWindow struct {
	Interval domain.CandleInterval
	Start    time.Time
	Count    int32
}

type CandlePage struct {
	Candles  []domain.Candle
	HasOlder bool
}

func (s *CandleService) GetCandles(ctx context.Context, exchangeName, externalID string, window CandleWindow) (CandlePage, error) {
	name := strings.ToLower(strings.TrimSpace(exchangeName))
	exchange, ok := s.exchanges[name]
	if !ok {
		return CandlePage{}, ErrUnknownExchange
	}
	step := time.Duration(window.Interval)
	switch window.Interval {
	case domain.FiveMinutes, domain.OneHour, domain.FourHours, domain.OneDay:
	default:
		return CandlePage{}, ErrInvalidCandleQuery
	}
	if externalID == "" || !utf8.ValidString(externalID) || utf8.RuneCountInString(externalID) > 255 ||
		strings.ContainsFunc(externalID, func(r rune) bool {
			return unicode.IsSpace(r) || unicode.IsControl(r) || r == '\uFEFF'
		}) {
		return CandlePage{}, ErrInvalidCandleQuery
	}
	from := window.Start.UTC()
	if window.Count < 1 || window.Count > maxCandleIntervals || from.UnixMilli() < 0 || !from.Equal(from.Truncate(step)) {
		return CandlePage{}, ErrInvalidCandleQuery
	}
	to := from.Add(step * time.Duration(window.Count))
	if to.After(time.Now()) {
		return CandlePage{}, ErrInvalidCandleQuery
	}

	candles, err := exchange.ListCandlesBefore(ctx, externalID, window.Interval, to, int(window.Count))
	if err != nil {
		return CandlePage{}, fmt.Errorf("load %s candles: %w", name, err)
	}
	lastOpen := to.Add(-step)
	candles = slices.DeleteFunc(candles, func(candle domain.Candle) bool {
		return candle.Unconfirmed || candle.Time.Before(from) || candle.Time.After(lastOpen)
	})
	slices.SortStableFunc(candles, func(a, b domain.Candle) int { return a.Time.Compare(b.Time) })
	candles = slices.CompactFunc(candles, func(a, b domain.Candle) bool { return a.Time.Equal(b.Time) })

	page := CandlePage{Candles: candles}
	if from.UnixMilli() == 0 {
		return page, nil
	}
	older, err := exchange.ListCandlesBefore(ctx, externalID, window.Interval, from, 1)
	if err != nil {
		return CandlePage{}, fmt.Errorf("check earlier %s candles: %w", name, err)
	}
	page.HasOlder = slices.ContainsFunc(older, func(candle domain.Candle) bool {
		return !candle.Unconfirmed && candle.Time.Before(from)
	})
	return page, nil
}
