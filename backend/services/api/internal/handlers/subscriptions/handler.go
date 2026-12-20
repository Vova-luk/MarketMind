package subscriptions

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"marketmind/api/internal/domain/exchanges"
	domainsubscriptions "marketmind/api/internal/domain/subscriptions"
	marketservice "marketmind/api/internal/service/markets"
	"marketmind/api/internal/utils/httpresponse"
	"marketmind/api/internal/utils/requestctx"
	"marketmind/api/internal/utils/requestparams"
)

type subscriptionService interface {
	ListPopularCoins(ctx context.Context) ([]domainsubscriptions.PopularCoins, error)
	Add(ctx context.Context, telegramUserID int64, key domainsubscriptions.MarketKey, seed domainsubscriptions.MarketSeed) (domainsubscriptions.Subscription, bool, error)
}

type SubscriptionCandlesReader interface {
	Get(ctx context.Context, telegramUserID, subscriptionID int64, window marketservice.CandleWindow) (marketservice.CandlePage, error)
}

type SubscriptionForecastReader interface {
	Get(ctx context.Context, telegramUserID, subscriptionID int64, horizon string) (marketservice.Forecast, error)
}

type Handler struct {
	repository domainsubscriptions.Repository
	service    subscriptionService
	candles    SubscriptionCandlesReader
	forecasts  SubscriptionForecastReader
	logger     *slog.Logger
}

func NewHandler(repository domainsubscriptions.Repository, service subscriptionService, candles SubscriptionCandlesReader, forecasts SubscriptionForecastReader, logger *slog.Logger) *Handler {
	return &Handler{repository: repository, service: service, candles: candles, forecasts: forecasts, logger: logger}
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	page, ok := requestparams.ParsePage(r.URL.RawQuery)
	if !ok {
		httpresponse.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid pagination parameters")
		return
	}
	ctx := r.Context()
	// RequireRegistered has already checked the authenticated identity.
	telegramUserID, _ := requestctx.TelegramUserID(ctx)
	subscriptions, err := h.repository.List(ctx, telegramUserID, page.Size+1, page.Offset())
	if err != nil {
		h.logger.ErrorContext(ctx, "list subscriptions", "error", err)
		httpresponse.WriteError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Could not list subscriptions")
		return
	}

	count := min(len(subscriptions), page.Size)
	items := make([]subscriptionResponse, 0, count)
	for _, subscription := range subscriptions[:count] {
		items = append(items, toSubscriptionResponse(subscription))
	}
	httpresponse.WriteJSON(w, http.StatusOK, struct {
		Items    []subscriptionResponse `json:"items"`
		NextPage *int                   `json:"next_page"`
	}{Items: items, NextPage: page.NextPage(len(subscriptions))})
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	subscriptionID, ok := requestparams.PathID(r, "subscription_id")
	if !ok {
		httpresponse.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid subscription ID")
		return
	}
	ctx := r.Context()
	telegramUserID, _ := requestctx.TelegramUserID(ctx)
	detail, err := h.repository.Get(ctx, telegramUserID, subscriptionID)
	if errors.Is(err, domainsubscriptions.ErrNotFound) {
		httpresponse.WriteError(w, http.StatusNotFound, "SUBSCRIPTION_NOT_FOUND", "Subscription not found")
		return
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "get subscription", "error", err)
		httpresponse.WriteError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Could not get subscription")
		return
	}
	httpresponse.WriteJSON(w, http.StatusOK, toDetailResponse(detail))
}

func (h *Handler) Candles(w http.ResponseWriter, r *http.Request) {
	subscriptionID, ok := requestparams.PathID(r, "subscription_id")
	if !ok {
		httpresponse.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid subscription ID")
		return
	}
	window, ok := readCandlesQuery(r.URL.RawQuery, time.Now())
	if !ok {
		httpresponse.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid candle query parameters")
		return
	}
	ctx := r.Context()
	telegramUserID, _ := requestctx.TelegramUserID(ctx)
	page, err := h.candles.Get(ctx, telegramUserID, subscriptionID, window)
	switch {
	case errors.Is(err, domainsubscriptions.ErrNotFound):
		httpresponse.WriteError(w, http.StatusNotFound, "SUBSCRIPTION_NOT_FOUND", "Subscription not found")
		return
	case errors.Is(err, exchanges.ErrNotFound):
		httpresponse.WriteError(w, http.StatusNotFound, "EXCHANGE_NOT_FOUND", "Exchange not found")
		return
	case errors.Is(err, marketservice.ErrCandlesNotImplemented):
		httpresponse.WriteError(w, http.StatusNotImplemented, "MARKET_CANDLES_NOT_IMPLEMENTED", "Candle history is not connected")
		return
	case errors.Is(err, marketservice.ErrCandlesUnavailable):
		h.logger.ErrorContext(ctx, "get exchange candles", "error", err)
		httpresponse.WriteError(w, http.StatusServiceUnavailable, "MARKET_CANDLES_UNAVAILABLE", "Candle history is unavailable")
		return
	case err != nil:
		h.logger.ErrorContext(ctx, "get market candles", "error", err)
		httpresponse.WriteError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Could not get market candles")
		return
	}

	candles := make([]candleResponse, 0, len(page.Candles))
	for _, item := range page.Candles {
		candles = append(candles, candleResponse{
			OpenTimeMS: item.OpenTime.UnixMilli(),
			Open:       item.Open,
			High:       item.High,
			Low:        item.Low,
			Close:      item.Close,
		})
	}
	httpresponse.WriteJSON(w, http.StatusOK, struct {
		StartMS  int64            `json:"start_ms"`
		WindowMS int64            `json:"window_ms"`
		Interval string           `json:"interval"`
		Candles  []candleResponse `json:"candles"`
		HasOlder bool             `json:"has_older"`
	}{
		StartMS:  window.Start.UnixMilli(),
		WindowMS: window.Duration().Milliseconds(),
		Interval: window.Interval.String(),
		Candles:  candles,
		HasOlder: page.HasOlder,
	})
}

func readCandlesQuery(raw string, now time.Time) (marketservice.CandleWindow, bool) {
	params, err := url.ParseQuery(raw)
	if err != nil {
		return marketservice.CandleWindow{}, false
	}
	for key, values := range params {
		if len(values) != 1 || (key != "range" && key != "start_ms") {
			return marketservice.CandleWindow{}, false
		}
	}

	var window marketservice.CandleWindow
	switch params.Get("range") {
	case "1d":
		window.Interval, window.Count = marketservice.FiveMinutes, 288
	case "7d":
		window.Interval, window.Count = marketservice.OneHour, 168
	case "30d":
		window.Interval, window.Count = marketservice.FourHours, 180
	default:
		return marketservice.CandleWindow{}, false
	}
	step := time.Duration(window.Interval)
	latestStart := now.UTC().Truncate(step).Add(-window.Duration())
	window.Start = latestStart
	if params.Has("start_ms") {
		startMS, err := strconv.ParseInt(params.Get("start_ms"), 10, 64)
		if err != nil || startMS < 0 || startMS > latestStart.UnixMilli() || startMS%step.Milliseconds() != 0 {
			return marketservice.CandleWindow{}, false
		}
		window.Start = time.UnixMilli(startMS).UTC()
	}
	return window, true
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	subscriptionID, ok := requestparams.PathID(r, "subscription_id")
	if !ok {
		httpresponse.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid subscription ID")
		return
	}
	ctx := r.Context()
	telegramUserID, _ := requestctx.TelegramUserID(ctx)
	err := h.repository.Delete(ctx, telegramUserID, subscriptionID)
	if errors.Is(err, domainsubscriptions.ErrNotFound) {
		httpresponse.WriteError(w, http.StatusNotFound, "SUBSCRIPTION_NOT_FOUND", "Subscription not found")
		return
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "delete subscription", "error", err)
		httpresponse.WriteError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Could not delete subscription")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
