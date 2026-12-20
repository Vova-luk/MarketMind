package application

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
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
	predict func(context.Context, *aipb.PredictCandlesRequest) (*aipb.PredictCandlesResponse, error)
}

func (s forecastRPCServer) PredictCandles(ctx context.Context, req *aipb.PredictCandlesRequest) (*aipb.PredictCandlesResponse, error) {
	return s.predict(ctx, req)
}

func newTestPredictor(t *testing.T, predict func(context.Context, *aipb.PredictCandlesRequest) (*aipb.PredictCandlesResponse, error)) *ai.Client {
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
						Open:       strconv.Itoa(i + 1), High: strconv.Itoa(i + 2), Low: fmt.Sprintf("%d.5", i),
						Close: strconv.Itoa(i + 1),
					}
				}
				return &exchangedatapb.GetCandlesResponse{Candles: candles}, nil
			})
			predictor := newTestPredictor(t, func(ctx context.Context, payload *aipb.PredictCandlesRequest) (*aipb.PredictCandlesResponse, error) {
				aiCalls.Add(1)
				if _, ok := ctx.Deadline(); !ok {
					t.Error("AI request has no deadline")
				}
				if payload.GetInterval() != mode.aiInterval || int(payload.GetHorizonSteps()) != mode.steps ||
					len(payload.GetCandles()) != 300 || payload.GetLastCandleTime().AsTime().UnixMilli() != asOfMS.Load() {
					t.Errorf("unexpected prediction request %+v", payload)
				}
				for i, candle := range payload.GetCandles() {
					if candle.Open != float64(i+1) || candle.High != float64(i+2) || candle.Low != float64(i)+0.5 ||
						candle.Close != float64(i+1) || candle.OpenTime.AsTime().UnixMilli() != asOfMS.Load()-int64(300-i)*mode.step.Milliseconds() {
						t.Errorf("candle at %d = %v", i, candle)
						break
					}
				}
				candles := make([]*aipb.Candle, mode.steps)
				for i := range candles {
					candles[i] = &aipb.Candle{
						OpenTime: timestamppb.New(payload.GetLastCandleTime().AsTime().Add(time.Duration(i) * mode.step)),
						Open:     300, High: 320, Low: 290, Close: 303,
					}
				}
				return &aipb.PredictCandlesResponse{
					Model: "amazon/chronos-3-mini", Interval: mode.aiInterval,
					LastCandleTime: payload.GetLastCandleTime(), Candles: candles,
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
				type chartCandle struct {
					OpenTimeMS int64  `json:"open_time_ms"`
					Open       string `json:"open"`
					High       string `json:"high"`
					Low        string `json:"low"`
					Close      string `json:"close"`
				}
				var result struct {
					Horizon    string        `json:"horizon"`
					Interval   string        `json:"interval"`
					AsOf       time.Time     `json:"as_of"`
					QuoteAsset string        `json:"quote_asset"`
					Model      string        `json:"model"`
					History    []chartCandle `json:"history"`
					Forecast   []chartCandle `json:"forecast"`
				}
				if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil || res.Code != http.StatusOK {
					t.Fatalf("got %d %s, error %v", res.Code, res.Body, err)
				}
				asOf := time.UnixMilli(asOfMS.Load()).UTC()
				if result.Horizon != mode.horizon || result.Interval != mode.interval || !result.AsOf.Equal(asOf) ||
					result.Model != "amazon/chronos-3-mini" || result.QuoteAsset != "USDT" ||
					len(result.History) != mode.steps || len(result.Forecast) != mode.steps {
					t.Fatalf("invalid forecast response %+v", result)
				}
				for i, candle := range result.History {
					index := 300 - mode.steps + i
					expected := chartCandle{
						OpenTimeMS: asOf.Add(time.Duration(i-mode.steps) * mode.step).UnixMilli(),
						Open:       strconv.Itoa(index + 1), High: strconv.Itoa(index + 2),
						Low: fmt.Sprintf("%d.5", index), Close: strconv.Itoa(index + 1),
					}
					if candle != expected {
						t.Fatalf("history candle %d: %+v, want %+v", i, candle, expected)
					}
				}
				for i, candle := range result.Forecast {
					expected := chartCandle{
						OpenTimeMS: asOf.Add(time.Duration(i) * mode.step).UnixMilli(),
						Open:       "300", High: "320", Low: "290", Close: "303",
					}
					if candle != expected {
						t.Fatalf("forecast candle %d: %+v, want %+v", i, candle, expected)
					}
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
						OpenTimeMs: start.Add(time.Duration(300-tc.history+i) * time.Hour).UnixMilli(),
						Open:       "99", High: "101", Low: "98", Close: "100",
					}
				}
				return &exchangedatapb.GetCandlesResponse{Candles: candles}, nil
			})
			predictor := newTestPredictor(t, func(context.Context, *aipb.PredictCandlesRequest) (*aipb.PredictCandlesResponse, error) {
				if tc.history < 128 {
					t.Error("unexpected AI request")
					return nil, status.Error(codes.Internal, "unexpected call")
				}
				if tc.aiStatus != codes.OK {
					return nil, status.Error(tc.aiStatus, "forecast failed")
				}
				return &aipb.PredictCandlesResponse{}, nil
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
