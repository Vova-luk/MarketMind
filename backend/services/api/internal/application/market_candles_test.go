package application

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"marketmind/api/internal/adapters/exchangedata"
	domainsubscriptions "marketmind/api/internal/domain/subscriptions"
	subscriptionhandlers "marketmind/api/internal/handlers/subscriptions"
	userhandlers "marketmind/api/internal/handlers/users"
	marketservice "marketmind/api/internal/service/markets"
	exchangedatapb "marketmind/gen/go/exchangedata"
)

type candleRPCFunc func(context.Context, *exchangedatapb.GetCandlesRequest) (*exchangedatapb.GetCandlesResponse, error)

func (f candleRPCFunc) GetCandles(ctx context.Context, req *exchangedatapb.GetCandlesRequest, _ ...grpc.CallOption) (*exchangedatapb.GetCandlesResponse, error) {
	return f(ctx, req)
}

type subscriptionMarketReaderFunc func(telegramUserID, subscriptionID int64) (domainsubscriptions.MarketReference, error)

func (f subscriptionMarketReaderFunc) GetMarketReference(_ context.Context, telegramUserID, subscriptionID int64) (domainsubscriptions.MarketReference, error) {
	return f(telegramUserID, subscriptionID)
}

func TestSubscriptionCandlesRoute(t *testing.T) {
	const botToken = "test-token"
	const ownerID = 123
	const candlesPath = "/api/v1/subscriptions/18/candles"
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	users := userhandlers.NewHandler(registerUserStub(nil), logger)
	reader := subscriptionMarketReaderFunc(func(telegramUserID, subscriptionID int64) (domainsubscriptions.MarketReference, error) {
		if telegramUserID != ownerID || (subscriptionID != 18 && subscriptionID != 19) {
			return domainsubscriptions.MarketReference{}, domainsubscriptions.ErrNotFound
		}
		return domainsubscriptions.MarketReference{
			Exchange:   domainsubscriptions.Exchange{Name: "OKX", Active: subscriptionID == 18},
			ExternalID: "BTC-USDT",
		}, nil
	})
	request := func(client exchangedatapb.MarketCandlesServiceClient, path string, telegramUserID int64) *httptest.ResponseRecorder {
		source := exchangedata.NewCandles(client, time.Second)
		handler := subscriptionhandlers.NewHandler(nil, nil, marketservice.NewCandleService(reader, source), logger)
		router := NewRouter(logger, botToken, users, nil, handler, nil, nil)
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if telegramUserID != 0 {
			req.Header.Set("Authorization", signedTelegramHeader(botToken, telegramUserID))
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}

	for _, tc := range []struct {
		path           string
		telegramUserID int64
		status         int
		code           string
	}{
		{candlesPath + "?range=1d", ownerID, http.StatusNotImplemented, "MARKET_CANDLES_NOT_IMPLEMENTED"},
		{"/api/v1/subscriptions/19/candles?range=1d", ownerID, http.StatusNotFound, "EXCHANGE_NOT_FOUND"},
		{"/api/v1/subscriptions/99/candles?range=1d", ownerID, http.StatusNotFound, "SUBSCRIPTION_NOT_FOUND"},
		{candlesPath + "?range=1d", 456, http.StatusNotFound, "SUBSCRIPTION_NOT_FOUND"},
		{candlesPath + "?range=1d", 0, http.StatusUnauthorized, "TELEGRAM_AUTH_INVALID"},
		{"/api/v1/subscriptions/018/candles?range=1d", ownerID, http.StatusBadRequest, "VALIDATION_ERROR"},
		{candlesPath, ownerID, http.StatusBadRequest, "VALIDATION_ERROR"},
		{candlesPath + "?range=1d&exchange_id=7", ownerID, http.StatusBadRequest, "VALIDATION_ERROR"},
		{candlesPath + "?range=1d&external_id=BTC-USDT", ownerID, http.StatusBadRequest, "VALIDATION_ERROR"},
		{candlesPath + "?range=90d", ownerID, http.StatusBadRequest, "VALIDATION_ERROR"},
		{candlesPath + "?range=1d&before_ms=1735689600001", ownerID, http.StatusBadRequest, "VALIDATION_ERROR"},
		{candlesPath + "?range=1d&before_ms=", ownerID, http.StatusBadRequest, "VALIDATION_ERROR"},
		{candlesPath + "?range=1d&range=7d", ownerID, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"/api/v1/markets/candles?range=1d", ownerID, http.StatusNotFound, ""},
	} {
		client := candleRPCFunc(func(context.Context, *exchangedatapb.GetCandlesRequest) (*exchangedatapb.GetCandlesResponse, error) {
			if tc.status != http.StatusNotImplemented {
				t.Errorf("unexpected candle RPC for %q and user %d", tc.path, tc.telegramUserID)
			}
			return nil, status.Error(codes.Unimplemented, "unknown service")
		})
		res := request(client, tc.path, tc.telegramUserID)
		if res.Code != tc.status || (tc.code != "" && !strings.Contains(res.Body.String(), `"code":"`+tc.code+`"`)) {
			t.Errorf("%q for user %d: got %d %s, want status %d and code %s", tc.path, tc.telegramUserID, res.Code, res.Body, tc.status, tc.code)
		}
	}

	firstTo := time.Date(2025, time.January, 2, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		mode     string
		interval string
		rpc      exchangedatapb.CandleInterval
		span     time.Duration
	}{
		{"1d", "5m", exchangedatapb.CandleInterval_CANDLE_INTERVAL_5_MINUTES, 24 * time.Hour},
		{"7d", "1h", exchangedatapb.CandleInterval_CANDLE_INTERVAL_1_HOUR, 7 * 24 * time.Hour},
		{"30d", "4h", exchangedatapb.CandleInterval_CANDLE_INTERVAL_4_HOURS, 30 * 24 * time.Hour},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			firstFrom := firstTo.Add(-tc.span)
			lastTo := firstFrom.Add(-tc.span)
			candleAt := func(openTimeMS int64) *exchangedatapb.Candle {
				return &exchangedatapb.Candle{OpenTimeMs: openTimeMS, Open: "1.00001", High: "2", Low: "0.99", Close: "1.5"}
			}
			client := candleRPCFunc(func(ctx context.Context, req *exchangedatapb.GetCandlesRequest) (*exchangedatapb.GetCandlesResponse, error) {
				if req.GetExchangeName() != "OKX" || req.GetExternalId() != "BTC-USDT" || req.GetInterval() != tc.rpc {
					t.Fatalf("unexpected RPC request: %v", req)
				}
				if _, ok := ctx.Deadline(); !ok || req.GetToMs()-req.GetFromMs() != tc.span.Milliseconds() {
					t.Fatalf("incorrect RPC window or missing deadline: %v", req)
				}
				switch req.GetToMs() {
				case firstTo.UnixMilli():
					return &exchangedatapb.GetCandlesResponse{
						Candles:  []*exchangedatapb.Candle{candleAt(req.GetFromMs())},
						HasOlder: true,
					}, nil
				case firstFrom.UnixMilli():
					return &exchangedatapb.GetCandlesResponse{HasOlder: true}, nil
				case lastTo.UnixMilli():
					return &exchangedatapb.GetCandlesResponse{Candles: []*exchangedatapb.Candle{candleAt(req.GetFromMs())}}, nil
				default:
					t.Fatalf("unexpected upper bound: %v", req.GetToMs())
					return nil, nil
				}
			})
			query := candlesPath + "?range=" + tc.mode + "&before_ms="
			res := request(client, query+fmt.Sprint(firstTo.UnixMilli()), ownerID)
			want := fmt.Sprintf(`{"interval":%q,"candles":[{"open_time_ms":%d,"open":"1.00001","high":"2","low":"0.99","close":"1.5"}],"next_before_ms":%d}`,
				tc.interval, firstFrom.UnixMilli(), firstFrom.UnixMilli())
			if res.Code != http.StatusOK || strings.TrimSpace(res.Body.String()) != want {
				t.Fatalf("got %d %s, want 200 %s", res.Code, res.Body, want)
			}
			res = request(client, query+fmt.Sprint(firstFrom.UnixMilli()), ownerID)
			want = fmt.Sprintf(`{"interval":%q,"candles":[],"next_before_ms":%d}`, tc.interval, lastTo.UnixMilli())
			if res.Code != http.StatusOK || strings.TrimSpace(res.Body.String()) != want {
				t.Fatalf("got %d %s, want 200 %s", res.Code, res.Body, want)
			}
			res = request(client, query+fmt.Sprint(lastTo.UnixMilli()), ownerID)
			want = fmt.Sprintf(`{"interval":%q,"candles":[{"open_time_ms":%d,"open":"1.00001","high":"2","low":"0.99","close":"1.5"}],"next_before_ms":null}`,
				tc.interval, lastTo.Add(-tc.span).UnixMilli())
			if res.Code != http.StatusOK || strings.TrimSpace(res.Body.String()) != want {
				t.Fatalf("got %d %s, want 200 %s", res.Code, res.Body, want)
			}
		})
	}
}
