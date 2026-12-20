package application

import (
	"context"
	"encoding/json"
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
		handler := subscriptionhandlers.NewHandler(nil, nil, marketservice.NewCandleService(reader, source), nil, logger)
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
		{candlesPath + "?range=1d&start_ms=1735689600001", ownerID, http.StatusBadRequest, "VALIDATION_ERROR"},
		{candlesPath + "?range=1d&start_ms=4102444800000", ownerID, http.StatusBadRequest, "VALIDATION_ERROR"},
		{candlesPath + "?range=1d&start_ms=-1", ownerID, http.StatusBadRequest, "VALIDATION_ERROR"},
		{candlesPath + "?range=1d&start_ms=", ownerID, http.StatusBadRequest, "VALIDATION_ERROR"},
		{candlesPath + "?range=1d&before_ms=1735689600000", ownerID, http.StatusBadRequest, "VALIDATION_ERROR"},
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

	type candleWindowResponse struct {
		StartMS  int64  `json:"start_ms"`
		WindowMS int64  `json:"window_ms"`
		Interval string `json:"interval"`
		HasOlder bool   `json:"has_older"`
		Candles  []struct {
			OpenTimeMS int64  `json:"open_time_ms"`
			Open       string `json:"open"`
		} `json:"candles"`
	}
	readPage := func(t *testing.T, res *httptest.ResponseRecorder) candleWindowResponse {
		t.Helper()
		var page candleWindowResponse
		if err := json.Unmarshal(res.Body.Bytes(), &page); err != nil || res.Code != http.StatusOK {
			t.Fatalf("got %d %s, error %v, want 200 with a candle page", res.Code, res.Body, err)
		}
		return page
	}

	t.Run("latest", func(t *testing.T) {
		const step = 5 * time.Minute
		const span = 24 * time.Hour
		var startMS int64
		client := candleRPCFunc(func(_ context.Context, req *exchangedatapb.GetCandlesRequest) (*exchangedatapb.GetCandlesResponse, error) {
			if req.StartMs == nil || req.GetCandleCount() != 288 {
				t.Fatalf("incorrect RPC window: %v", req)
			}
			startMS = req.GetStartMs()
			return &exchangedatapb.GetCandlesResponse{}, nil
		})
		earliest := time.Now().UTC().Truncate(step).Add(-span).UnixMilli()
		page := readPage(t, request(client, candlesPath+"?range=1d", ownerID))
		latest := time.Now().UTC().Truncate(step).Add(-span).UnixMilli()
		if startMS < earliest || startMS > latest || startMS%step.Milliseconds() != 0 ||
			page.StartMS != startMS || page.WindowMS != span.Milliseconds() || page.Interval != "5m" {
			t.Fatalf("incorrect latest window: %+v, RPC start %d, start bounds [%d, %d]", page, startMS, earliest, latest)
		}
	})

	firstStart := time.Date(2025, time.January, 2, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		mode     string
		interval string
		rpc      exchangedatapb.CandleInterval
		span     time.Duration
		count    int32
	}{
		{"1d", "5m", exchangedatapb.CandleInterval_CANDLE_INTERVAL_5_MINUTES, 24 * time.Hour, 288},
		{"7d", "1h", exchangedatapb.CandleInterval_CANDLE_INTERVAL_1_HOUR, 7 * 24 * time.Hour, 168},
		{"30d", "4h", exchangedatapb.CandleInterval_CANDLE_INTERVAL_4_HOURS, 30 * 24 * time.Hour, 180},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			emptyStart := firstStart.Add(-tc.span).UnixMilli()
			oldestStart := firstStart.Add(-3 * tc.span).UnixMilli()
			client := candleRPCFunc(func(ctx context.Context, req *exchangedatapb.GetCandlesRequest) (*exchangedatapb.GetCandlesResponse, error) {
				if req.GetExchangeName() != "OKX" || req.GetExternalId() != "BTC-USDT" || req.GetInterval() != tc.rpc {
					t.Fatalf("unexpected RPC request: %v", req)
				}
				if _, ok := ctx.Deadline(); !ok || req.StartMs == nil || req.GetCandleCount() != tc.count {
					t.Fatalf("incorrect RPC window or missing deadline: %v", req)
				}
				startMS := req.GetStartMs()
				page := &exchangedatapb.GetCandlesResponse{HasOlder: startMS > oldestStart}
				if startMS != emptyStart {
					page.Candles = []*exchangedatapb.Candle{{OpenTimeMs: startMS, Open: "1.00001", High: "2", Low: "0.99", Close: "1.5"}}
				}
				return page, nil
			})
			startMS := firstStart.UnixMilli()
			for _, movement := range []int64{0, -1, -1, -1, 1} {
				startMS += movement * tc.span.Milliseconds()
				path := fmt.Sprintf("%s?range=%s&start_ms=%d", candlesPath, tc.mode, startMS)
				page := readPage(t, request(client, path, ownerID))
				if page.StartMS != startMS || page.Interval != tc.interval || page.WindowMS != tc.span.Milliseconds() || page.HasOlder != (startMS > oldestStart) {
					t.Fatalf("incorrect candle page for start %d: %+v", startMS, page)
				}
				if startMS == emptyStart {
					if page.Candles == nil || len(page.Candles) != 0 {
						t.Fatalf("expected an empty candle array: %+v", page)
					}
				} else if len(page.Candles) != 1 || page.Candles[0].OpenTimeMS != startMS || page.Candles[0].Open != "1.00001" {
					t.Fatalf("incorrect candle for start %d: %+v", startMS, page.Candles)
				}
			}
		})
	}
}
