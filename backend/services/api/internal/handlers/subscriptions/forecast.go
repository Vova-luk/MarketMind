package subscriptions

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"marketmind/api/internal/domain/exchanges"
	domainsubscriptions "marketmind/api/internal/domain/subscriptions"
	marketservice "marketmind/api/internal/service/markets"
	"marketmind/api/internal/utils/httpresponse"
	"marketmind/api/internal/utils/requestctx"
	"marketmind/api/internal/utils/requestparams"
)

func (h *Handler) Forecast(w http.ResponseWriter, r *http.Request) {
	subscriptionID, ok := requestparams.PathID(r, "subscription_id")
	if !ok {
		httpresponse.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid subscription ID")
		return
	}
	mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" || (params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8")) {
		httpresponse.WriteError(w, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", "Expected application/json")
		return
	}
	var body struct {
		Horizon string `json:"horizon"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8*1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil || decoder.Decode(new(json.RawMessage)) != io.EOF {
		httpresponse.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid forecast body")
		return
	}

	ctx := r.Context()
	telegramUserID, _ := requestctx.TelegramUserID(ctx)
	result, err := h.forecasts.Get(ctx, telegramUserID, subscriptionID, body.Horizon)
	switch {
	case errors.Is(err, marketservice.ErrInvalidForecastHorizon):
		httpresponse.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid forecast horizon")
	case errors.Is(err, domainsubscriptions.ErrNotFound):
		httpresponse.WriteError(w, http.StatusNotFound, "SUBSCRIPTION_NOT_FOUND", "Subscription not found")
	case errors.Is(err, exchanges.ErrNotFound):
		httpresponse.WriteError(w, http.StatusNotFound, "EXCHANGE_NOT_FOUND", "Exchange not found")
	case errors.Is(err, marketservice.ErrInsufficientForecastHistory):
		httpresponse.WriteError(w, http.StatusUnprocessableEntity, "INSUFFICIENT_FORECAST_HISTORY", "Insufficient consecutive candle history")
	case errors.Is(err, marketservice.ErrForecastBusy):
		httpresponse.WriteError(w, http.StatusTooManyRequests, "FORECAST_BUSY", "Forecast service is busy")
	case errors.Is(err, context.DeadlineExceeded):
		h.logger.ErrorContext(ctx, "forecast deadline exceeded", "error", err)
		httpresponse.WriteError(w, http.StatusGatewayTimeout, "FORECAST_TIMEOUT", "Forecast request timed out")
	case errors.Is(err, marketservice.ErrCandlesNotImplemented):
		httpresponse.WriteError(w, http.StatusNotImplemented, "MARKET_CANDLES_NOT_IMPLEMENTED", "Candle history is not connected")
	case errors.Is(err, marketservice.ErrCandlesUnavailable):
		h.logger.ErrorContext(ctx, "get forecast candles", "error", err)
		httpresponse.WriteError(w, http.StatusServiceUnavailable, "MARKET_CANDLES_UNAVAILABLE", "Candle history is unavailable")
	case errors.Is(err, marketservice.ErrForecastUnavailable):
		h.logger.ErrorContext(ctx, "get AI forecast", "error", err)
		httpresponse.WriteError(w, http.StatusServiceUnavailable, "FORECAST_UNAVAILABLE", "Forecast service is unavailable")
	case err != nil:
		h.logger.ErrorContext(ctx, "get subscription forecast", "error", err)
		httpresponse.WriteError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Could not get market forecast")
	default:
		httpresponse.WriteJSON(w, http.StatusOK, forecastResponse{
			Horizon: result.Horizon, Interval: result.Interval, AsOf: result.AsOf,
			QuoteAsset: result.QuoteAsset, Model: result.Model,
			History: toCandleResponses(result.History), Forecast: toCandleResponses(result.Predicted),
		})
	}
}
