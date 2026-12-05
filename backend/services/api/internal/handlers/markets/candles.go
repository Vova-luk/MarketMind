package markets

import (
	"errors"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"marketmind/api/internal/domain/exchanges"
	"marketmind/api/internal/domain/markets"
	service "marketmind/api/internal/service/markets"
	"marketmind/api/internal/utils/httpresponse"
)

type candle struct {
	OpenTimeMS int64  `json:"open_time_ms"`
	Open       string `json:"open"`
	High       string `json:"high"`
	Low        string `json:"low"`
	Close      string `json:"close"`
}

func (h *Handler) Candles(w http.ResponseWriter, r *http.Request) {
	market, window, ok := readCandlesQuery(r.URL.RawQuery, time.Now())
	if !ok {
		httpresponse.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid candle query parameters")
		return
	}
	ctx := r.Context()
	page, err := h.service.Candles(ctx, market, window)
	switch {
	case errors.Is(err, exchanges.ErrNotFound):
		httpresponse.WriteError(w, http.StatusNotFound, "EXCHANGE_NOT_FOUND", "Exchange not found")
		return
	case errors.Is(err, service.ErrCandlesNotImplemented):
		httpresponse.WriteError(w, http.StatusNotImplemented, "MARKET_CANDLES_NOT_IMPLEMENTED", "Candle history is not connected")
		return
	case errors.Is(err, service.ErrCandlesUnavailable):
		h.logger.ErrorContext(ctx, "get exchange candles", "error", err)
		httpresponse.WriteError(w, http.StatusServiceUnavailable, "MARKET_CANDLES_UNAVAILABLE", "Candle history is unavailable")
		return
	case err != nil:
		h.logger.ErrorContext(ctx, "get market candles", "error", err)
		httpresponse.WriteError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Could not get market candles")
		return
	}

	candles := make([]candle, 0, len(page.Candles))
	for _, item := range page.Candles {
		candles = append(candles, candle{
			OpenTimeMS: item.OpenTime.UnixMilli(),
			Open:       item.Open,
			High:       item.High,
			Low:        item.Low,
			Close:      item.Close,
		})
	}
	var nextBeforeMS *int64
	if page.HasOlder {
		beforeMS := window.From.UnixMilli()
		nextBeforeMS = &beforeMS
	}
	httpresponse.WriteJSON(w, http.StatusOK, struct {
		Interval     service.CandleInterval `json:"interval"`
		Candles      []candle               `json:"candles"`
		NextBeforeMS *int64                 `json:"next_before_ms"`
	}{Interval: window.Interval, Candles: candles, NextBeforeMS: nextBeforeMS})
}

func readCandlesQuery(raw string, now time.Time) (markets.Key, service.CandleWindow, bool) {
	params, err := url.ParseQuery(raw)
	if err != nil {
		return markets.Key{}, service.CandleWindow{}, false
	}
	for key, values := range params {
		if len(values) != 1 {
			return markets.Key{}, service.CandleWindow{}, false
		}
		switch key {
		case "exchange_id", "external_id", "range", "before_ms":
		default:
			return markets.Key{}, service.CandleWindow{}, false
		}
	}
	exchangeID, validExchange := queryInt(params, "exchange_id", 0, math.MaxInt32)
	market := markets.Key{ExchangeID: exchangeID, ExternalID: params.Get("external_id")}
	if !validExchange || !market.Valid() {
		return markets.Key{}, service.CandleWindow{}, false
	}

	var interval service.CandleInterval
	var step, span time.Duration
	switch params.Get("range") {
	case "1d":
		interval, step, span = service.FiveMinutes, 5*time.Minute, 24*time.Hour
	case "7d":
		interval, step, span = service.OneHour, time.Hour, 7*24*time.Hour
	case "30d":
		interval, step, span = service.FourHours, 4*time.Hour, 30*24*time.Hour
	default:
		return markets.Key{}, service.CandleWindow{}, false
	}
	to := now.UTC().Truncate(step)
	if params.Has("before_ms") {
		beforeMS, err := strconv.ParseInt(params.Get("before_ms"), 10, 64)
		if err != nil || beforeMS < span.Milliseconds() || beforeMS > to.UnixMilli() || beforeMS%step.Milliseconds() != 0 {
			return markets.Key{}, service.CandleWindow{}, false
		}
		to = time.UnixMilli(beforeMS).UTC()
	}
	return market, service.CandleWindow{Interval: interval, From: to.Add(-span), To: to}, true
}
