package grpc

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"marketmind/exchange-data/internal/domain"
	"marketmind/exchange-data/internal/service"
	"marketmind/gen/go/exchangedata"
)

type CandlesHandler struct {
	exchangedata.UnimplementedMarketCandlesServiceServer
	candles *service.CandleService
	logger  *slog.Logger
}

func NewCandlesHandler(candles *service.CandleService, logger *slog.Logger) *CandlesHandler {
	return &CandlesHandler{candles: candles, logger: logger}
}

func (h *CandlesHandler) GetCandles(ctx context.Context, req *exchangedata.GetCandlesRequest) (*exchangedata.GetCandlesResponse, error) {
	var interval domain.CandleInterval
	switch req.GetInterval() {
	case exchangedata.CandleInterval_CANDLE_INTERVAL_5_MINUTES:
		interval = domain.FiveMinutes
	case exchangedata.CandleInterval_CANDLE_INTERVAL_1_HOUR:
		interval = domain.OneHour
	case exchangedata.CandleInterval_CANDLE_INTERVAL_4_HOURS:
		interval = domain.FourHours
	case exchangedata.CandleInterval_CANDLE_INTERVAL_1_DAY:
		interval = domain.OneDay
	default:
		return nil, status.Error(codes.InvalidArgument, "Unsupported candle interval")
	}
	if req.StartMs == nil {
		return nil, status.Error(codes.InvalidArgument, "Candle window start is required")
	}
	page, err := h.candles.GetCandles(ctx, req.GetExchangeName(), req.GetExternalId(), service.CandleWindow{
		Interval: interval,
		Start:    time.UnixMilli(req.GetStartMs()),
		Count:    req.GetCandleCount(),
	})
	switch {
	case errors.Is(err, service.ErrUnknownExchange):
		return nil, status.Error(codes.InvalidArgument, "Unknown exchange")
	case errors.Is(err, service.ErrInvalidCandleQuery):
		return nil, status.Error(codes.InvalidArgument, "Invalid candle query parameters")
	case err != nil:
		if ctx.Err() != nil {
			return nil, status.FromContextError(ctx.Err()).Err()
		}
		h.logger.ErrorContext(ctx, "get exchange candles", "error", err)
		return nil, status.Error(codes.Unavailable, "Candle history is unavailable")
	}

	response := &exchangedata.GetCandlesResponse{
		Candles: make([]*exchangedata.Candle, 0, len(page.Candles)), HasOlder: page.HasOlder,
	}
	for _, candle := range page.Candles {
		response.Candles = append(response.Candles, &exchangedata.Candle{
			OpenTimeMs: candle.Time.UnixMilli(),
			Open:       candle.Open,
			High:       candle.High,
			Low:        candle.Low,
			Close:      candle.Close,
		})
	}
	return response, nil
}
