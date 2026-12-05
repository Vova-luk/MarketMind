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
	markethandlers "marketmind/api/internal/handlers/markets"
	userhandlers "marketmind/api/internal/handlers/users"
	marketservice "marketmind/api/internal/service/markets"
	exchangedatapb "marketmind/gen/go/exchangedata"
)

type candleRPCFunc func(context.Context, *exchangedatapb.GetCandlesRequest) (*exchangedatapb.GetCandlesResponse, error)

func (f candleRPCFunc) GetCandles(ctx context.Context, req *exchangedatapb.GetCandlesRequest, _ ...grpc.CallOption) (*exchangedatapb.GetCandlesResponse, error) {
	return f(ctx, req)
}

func TestMarketCandlesRoute(t *testing.T) {
	const botToken = "test-token"
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	users := userhandlers.NewHandler(registerUserStub(nil), logger)
	request := func(client exchangedatapb.MarketCandlesServiceClient, query string) *httptest.ResponseRecorder {
		source := exchangedata.NewCandles(client, time.Second)
		handler := markethandlers.NewHandler(marketservice.NewService(activeExchangeStub{}, nil, source), logger)
		router := NewRouter(logger, botToken, users, nil, nil, nil, handler)
		req := httptest.NewRequest(http.MethodGet, "/api/v1/markets/candles?"+query, nil)
		req.Header.Set("Authorization", signedTelegramHeader(botToken, 123))
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}

	const marketQuery = "exchange_id=7&external_id=BTC-USDT&range="
	oldExchangeData := candleRPCFunc(func(context.Context, *exchangedatapb.GetCandlesRequest) (*exchangedatapb.GetCandlesResponse, error) {
		return nil, status.Error(codes.Unimplemented, "unknown service")
	})
	for _, tc := range []struct {
		query  string
		status int
		code   string
	}{
		{marketQuery + "1d", http.StatusNotImplemented, "MARKET_CANDLES_NOT_IMPLEMENTED"},
		{"exchange_id=99&external_id=BTC-USDT&range=1d", http.StatusNotFound, "EXCHANGE_NOT_FOUND"},
		{"external_id=BTC-USDT&range=1d", http.StatusBadRequest, "VALIDATION_ERROR"},
		{"exchange_id=7&external_id=BTC+USDT&range=1d", http.StatusBadRequest, "VALIDATION_ERROR"},
		{marketQuery + "90d", http.StatusBadRequest, "VALIDATION_ERROR"},
		{marketQuery + "1d&before_ms=1735689600001", http.StatusBadRequest, "VALIDATION_ERROR"},
		{marketQuery + "1d&before_ms=", http.StatusBadRequest, "VALIDATION_ERROR"},
		{marketQuery + "1d&range=7d", http.StatusBadRequest, "VALIDATION_ERROR"},
	} {
		res := request(oldExchangeData, tc.query)
		if res.Code != tc.status || !strings.Contains(res.Body.String(), `"code":"`+tc.code+`"`) {
			t.Errorf("%q: got %d %s, want status %d and code %s", tc.query, res.Code, res.Body, tc.status, tc.code)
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
			query := marketQuery + tc.mode + "&before_ms="
			res := request(client, query+fmt.Sprint(firstTo.UnixMilli()))
			want := fmt.Sprintf(`{"interval":%q,"candles":[{"open_time_ms":%d,"open":"1.00001","high":"2","low":"0.99","close":"1.5"}],"next_before_ms":%d}`,
				tc.interval, firstFrom.UnixMilli(), firstFrom.UnixMilli())
			if res.Code != http.StatusOK || strings.TrimSpace(res.Body.String()) != want {
				t.Fatalf("got %d %s, want 200 %s", res.Code, res.Body, want)
			}
			res = request(client, query+fmt.Sprint(firstFrom.UnixMilli()))
			want = fmt.Sprintf(`{"interval":%q,"candles":[],"next_before_ms":%d}`, tc.interval, lastTo.UnixMilli())
			if res.Code != http.StatusOK || strings.TrimSpace(res.Body.String()) != want {
				t.Fatalf("got %d %s, want 200 %s", res.Code, res.Body, want)
			}
			res = request(client, query+fmt.Sprint(lastTo.UnixMilli()))
			want = fmt.Sprintf(`{"interval":%q,"candles":[{"open_time_ms":%d,"open":"1.00001","high":"2","low":"0.99","close":"1.5"}],"next_before_ms":null}`,
				tc.interval, lastTo.Add(-tc.span).UnixMilli())
			if res.Code != http.StatusOK || strings.TrimSpace(res.Body.String()) != want {
				t.Fatalf("got %d %s, want 200 %s", res.Code, res.Body, want)
			}
		})
	}
}
