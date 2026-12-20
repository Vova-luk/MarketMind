package application

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/timestamppb"

	"marketmind/api/internal/adapters/ai"
	"marketmind/api/internal/adapters/exchangedata"
	domainsubscriptions "marketmind/api/internal/domain/subscriptions"
	subscriptionhandlers "marketmind/api/internal/handlers/subscriptions"
	userhandlers "marketmind/api/internal/handlers/users"
	marketservice "marketmind/api/internal/service/markets"
	aipb "marketmind/gen/go/ai"
	exchangedatapb "marketmind/gen/go/exchangedata"
)

type forecastRPCServer struct {
	aipb.UnimplementedForecastServiceServer
	predict func(context.Context, *aipb.PredictRequest) (*aipb.PredictResponse, error)
}

func (s forecastRPCServer) Predict(ctx context.Context, req *aipb.PredictRequest) (*aipb.PredictResponse, error) {
	return s.predict(ctx, req)
}

func newTestPredictor(t *testing.T, predict func(context.Context, *aipb.PredictRequest) (*aipb.PredictResponse, error)) *ai.Client {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer()
	aipb.RegisterForecastServiceServer(server, forecastRPCServer{predict: predict})
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	conn, err := grpc.NewClient("passthrough:///ai",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return ai.NewClient(aipb.NewForecastServiceClient(conn), time.Second)
}

func TestSubscriptionForecastRoute(t *testing.T) {
	const botToken = "test-token"
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	reader := subscriptionMarketReaderFunc(func(userID, subscriptionID int64) (domainsubscriptions.MarketReference, error) {
		if !(userID == 123 && subscriptionID == 18 || userID == 456 && subscriptionID == 20) {
			return domainsubscriptions.MarketReference{}, domainsubscriptions.ErrNotFound
		}
		return domainsubscriptions.MarketReference{
			Exchange:   domainsubscriptions.Exchange{Name: "OKX", Active: true},
			ExternalID: "BTC-USDT",
			QuoteAsset: "USDT",
		}, nil
	})
	for _, mode := range []struct {
		horizon, interval string
		rpcInterval       exchangedatapb.CandleInterval
		aiInterval        aipb.CandleInterval
		step              time.Duration
		steps             int
	}{
		{"1d", "1h", exchangedatapb.CandleInterval_CANDLE_INTERVAL_1_HOUR, aipb.CandleInterval_CANDLE_INTERVAL_1_HOUR, time.Hour, 24},
		{"7d", "4h", exchangedatapb.CandleInterval_CANDLE_INTERVAL_4_HOURS, aipb.CandleInterval_CANDLE_INTERVAL_4_HOURS, 4 * time.Hour, 42},
		{"30d", "1d", exchangedatapb.CandleInterval_CANDLE_INTERVAL_1_DAY, aipb.CandleInterval_CANDLE_INTERVAL_1_DAY, 24 * time.Hour, 30},
	} {
		t.Run(mode.horizon, func(t *testing.T) {
			var candleCalls, aiCalls atomic.Int32
			var asOfMS atomic.Int64
			candleClient := candleRPCFunc(func(_ context.Context, req *exchangedatapb.GetCandlesRequest) (*exchangedatapb.GetCandlesResponse, error) {
				candleCalls.Add(1)
				if req.GetExchangeName() != "OKX" || req.GetExternalId() != "BTC-USDT" ||
					req.GetInterval() != mode.rpcInterval || req.GetCandleCount() != 300 || req.StartMs == nil {
					t.Errorf("unexpected candle request %v", req)
				}
				start := time.UnixMilli(req.GetStartMs()).UTC()
				asOf := start.Add(300 * mode.step)
				asOfMS.Store(asOf.UnixMilli())
				if !asOf.Equal(asOf.Truncate(mode.step)) || asOf.After(time.Now()) {
					t.Errorf("unexpected forecast cutoff %v", asOf)
				}
				candles := make([]*exchangedatapb.Candle, 300)
				for i := range candles {
					candles[i] = &exchangedatapb.Candle{
						OpenTimeMs: start.Add(time.Duration(i) * mode.step).UnixMilli(),
						Close:      strconv.Itoa(i + 1),
					}
				}
				return &exchangedatapb.GetCandlesResponse{Candles: candles}, nil
			})
			predictor := newTestPredictor(t, func(ctx context.Context, payload *aipb.PredictRequest) (*aipb.PredictResponse, error) {
				aiCalls.Add(1)
				if _, ok := ctx.Deadline(); !ok {
					t.Error("AI request has no deadline")
				}
				if payload.GetInterval() != mode.aiInterval || int(payload.GetHorizonSteps()) != mode.steps ||
					len(payload.GetPrices()) != 300 || payload.GetLastCandleTime().AsTime().UnixMilli() != asOfMS.Load() {
					t.Errorf("unexpected prediction request %+v", payload)
				}
				for i, price := range payload.GetPrices() {
					if price != float64(i+1) {
						t.Errorf("price at %d = %v", i, price)
						break
					}
				}
				points := make([]*aipb.ForecastPoint, mode.steps)
				for i := range points {
					points[i] = &aipb.ForecastPoint{
						Timestamp: timestamppb.New(payload.GetLastCandleTime().AsTime().Add(time.Duration(i+1) * mode.step)),
						P10:       290, P50: 303, P90: 320,
					}
				}
				return &aipb.PredictResponse{
					Model: "amazon/chronos-3-mini", Interval: mode.aiInterval,
					LastCandleTime: payload.GetLastCandleTime(), Points: points,
				}, nil
			})
			service := marketservice.NewForecastService(reader, exchangedata.NewCandles(candleClient, time.Second), predictor, 2*time.Second)
			handler := subscriptionhandlers.NewHandler(nil, nil, nil, service, logger)
			router := NewRouter(logger, botToken, userhandlers.NewHandler(registerUserStub(nil), logger), nil, handler, nil, nil)

			for _, owner := range []struct {
				userID         int64
				subscriptionID int64
			}{{123, 18}, {456, 20}} {
				path := fmt.Sprintf("/api/v1/subscriptions/%d/forecast", owner.subscriptionID)
				req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(fmt.Sprintf(`{"horizon":%q}`, mode.horizon)))
				req.Header.Set("Authorization", signedTelegramHeader(botToken, owner.userID))
				req.Header.Set("Content-Type", "application/json")
				res := httptest.NewRecorder()
				router.ServeHTTP(res, req)
				var result marketservice.Forecast
				if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil || res.Code != http.StatusOK {
					t.Fatalf("got %d %s, error %v", res.Code, res.Body, err)
				}
				asOf := time.UnixMilli(asOfMS.Load()).UTC()
				if result.Horizon != mode.horizon || result.Interval != mode.interval || !result.AsOf.Equal(asOf) ||
					result.ReferencePrice != 300 || result.PredictedPrice != 303 || math.Abs(result.PredictedChangePercent-1) > 1e-9 ||
					result.Model != "amazon/chronos-3-mini" || result.QuoteAsset != "USDT" || len(result.Points) != mode.steps ||
					!result.Points[len(result.Points)-1].Timestamp.Equal(asOf.Add(time.Duration(mode.steps)*mode.step)) {
					t.Fatalf("invalid forecast response %+v", result)
				}
			}
			if candleCalls.Load() != 1 || aiCalls.Load() != 1 {
				t.Fatalf("repeated forecast called candles %d and AI %d times", candleCalls.Load(), aiCalls.Load())
			}
		})
	}
}

func TestSubscriptionForecastErrors(t *testing.T) {
	const botToken = "test-token"
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	reader := subscriptionMarketReaderFunc(func(userID, subscriptionID int64) (domainsubscriptions.MarketReference, error) {
		if userID != 123 || subscriptionID != 18 && subscriptionID != 19 {
			return domainsubscriptions.MarketReference{}, domainsubscriptions.ErrNotFound
		}
		return domainsubscriptions.MarketReference{
			Exchange: domainsubscriptions.Exchange{Name: "OKX", Active: subscriptionID == 18}, ExternalID: "BTC-USDT", QuoteAsset: "USDT",
		}, nil
	})
	for _, tc := range []struct {
		name       string
		body       string
		id         string
		userID     int64
		mediaType  string
		history    int
		aiStatus   codes.Code
		wantStatus int
		wantCode   string
	}{
		{"invalid horizon", `{"horizon":"365d"}`, "18", 123, "application/json", 0, 0, 400, "VALIDATION_ERROR"},
		{"missing horizon", `{}`, "18", 123, "application/json", 0, 0, 400, "VALIDATION_ERROR"},
		{"extra field", `{"horizon":"1d","prices":[1,2]}`, "18", 123, "application/json", 0, 0, 400, "VALIDATION_ERROR"},
		{"invalid subscription", `{"horizon":"1d"}`, "018", 123, "application/json", 0, 0, 400, "VALIDATION_ERROR"},
		{"unauthenticated", `{"horizon":"1d"}`, "18", 0, "application/json", 0, 0, 401, "TELEGRAM_AUTH_INVALID"},
		{"wrong owner", `{"horizon":"1d"}`, "18", 456, "application/json", 0, 0, 404, "SUBSCRIPTION_NOT_FOUND"},
		{"inactive exchange", `{"horizon":"1d"}`, "19", 123, "application/json", 0, 0, 404, "EXCHANGE_NOT_FOUND"},
		{"unsupported media", `{"horizon":"1d"}`, "18", 123, "text/plain", 0, 0, 415, "UNSUPPORTED_MEDIA_TYPE"},
		{"short history", `{"horizon":"1d"}`, "18", 123, "application/json", 127, 0, 422, "INSUFFICIENT_FORECAST_HISTORY"},
		{"busy", `{"horizon":"1d"}`, "18", 123, "application/json", 128, codes.ResourceExhausted, 429, "FORECAST_BUSY"},
		{"AI unavailable", `{"horizon":"1d"}`, "18", 123, "application/json", 128, codes.Internal, 503, "FORECAST_UNAVAILABLE"},
		{"AI canceled", `{"horizon":"1d"}`, "18", 123, "application/json", 128, codes.Canceled, 503, "FORECAST_UNAVAILABLE"},
		{"invalid AI response", `{"horizon":"1d"}`, "18", 123, "application/json", 128, codes.OK, 503, "FORECAST_UNAVAILABLE"},
		{"AI timeout", `{"horizon":"1d"}`, "18", 123, "application/json", 128, codes.DeadlineExceeded, 504, "FORECAST_TIMEOUT"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candleClient := candleRPCFunc(func(_ context.Context, req *exchangedatapb.GetCandlesRequest) (*exchangedatapb.GetCandlesResponse, error) {
				if tc.history == 0 {
					t.Error("unexpected candle request")
				}
				start := time.UnixMilli(req.GetStartMs()).UTC()
				candles := make([]*exchangedatapb.Candle, tc.history)
				for i := range candles {
					candles[i] = &exchangedatapb.Candle{
						OpenTimeMs: start.Add(time.Duration(300-tc.history+i) * time.Hour).UnixMilli(), Close: "100",
					}
				}
				return &exchangedatapb.GetCandlesResponse{Candles: candles}, nil
			})
			predictor := newTestPredictor(t, func(context.Context, *aipb.PredictRequest) (*aipb.PredictResponse, error) {
				if tc.history < 128 {
					t.Error("unexpected AI request")
					return nil, status.Error(codes.Internal, "unexpected call")
				}
				if tc.aiStatus != codes.OK {
					return nil, status.Error(tc.aiStatus, "forecast failed")
				}
				return &aipb.PredictResponse{}, nil
			})
			service := marketservice.NewForecastService(reader, exchangedata.NewCandles(candleClient, time.Second), predictor, 2*time.Second)
			handler := subscriptionhandlers.NewHandler(nil, nil, nil, service, logger)
			router := NewRouter(logger, botToken, userhandlers.NewHandler(registerUserStub(nil), logger), nil, handler, nil, nil)
			req := httptest.NewRequest(http.MethodPost, "/api/v1/subscriptions/"+tc.id+"/forecast", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", tc.mediaType)
			if tc.userID != 0 {
				req.Header.Set("Authorization", signedTelegramHeader(botToken, tc.userID))
			}
			res := httptest.NewRecorder()
			router.ServeHTTP(res, req)
			if res.Code != tc.wantStatus || !strings.Contains(res.Body.String(), `"code":"`+tc.wantCode+`"`) {
				t.Fatalf("got %d %s, want %d %s", res.Code, res.Body, tc.wantStatus, tc.wantCode)
			}
		})
	}
}
