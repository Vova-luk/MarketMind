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

	"marketmind/api/internal/adapters/exchangedata"
	markethandlers "marketmind/api/internal/handlers/markets"
	userhandlers "marketmind/api/internal/handlers/users"
	marketservice "marketmind/api/internal/service/markets"
)

type candleSourceFunc func(string, string, marketservice.CandleWindow) (marketservice.CandlePage, error)

func (f candleSourceFunc) GetCandles(_ context.Context, exchangeName, externalID string, window marketservice.CandleWindow) (marketservice.CandlePage, error) {
	return f(exchangeName, externalID, window)
}

func TestMarketCandlesRoute(t *testing.T) {
	const botToken = "test-token"
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	users := userhandlers.NewHandler(registerUserStub(nil), logger)
	request := func(source marketservice.CandleSource, query string) *httptest.ResponseRecorder {
		handler := markethandlers.NewHandler(marketservice.NewService(activeExchangeStub{}, nil, source), logger)
		router := NewRouter(logger, botToken, users, nil, nil, nil, handler)
		req := httptest.NewRequest(http.MethodGet, "/api/v1/markets/candles?"+query, nil)
		req.Header.Set("Authorization", signedTelegramHeader(botToken, 123))
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}

	const marketQuery = "exchange_id=7&external_id=BTC-USDT&range="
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
		res := request(exchangedata.CandlesStub{}, tc.query)
		if res.Code != tc.status || !strings.Contains(res.Body.String(), `"code":"`+tc.code+`"`) {
			t.Errorf("%q: got %d %s, want status %d and code %s", tc.query, res.Code, res.Body, tc.status, tc.code)
		}
	}

	firstTo := time.Date(2025, time.January, 2, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		mode     string
		interval marketservice.CandleInterval
		span     time.Duration
	}{
		{"1d", marketservice.FiveMinutes, 24 * time.Hour},
		{"7d", marketservice.OneHour, 7 * 24 * time.Hour},
		{"30d", marketservice.FourHours, 30 * 24 * time.Hour},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			firstFrom := firstTo.Add(-tc.span)
			lastTo := firstFrom.Add(-tc.span)
			candleAt := func(openTime time.Time) marketservice.Candle {
				return marketservice.Candle{OpenTime: openTime, Open: "1.00001", High: "2", Low: "0.99", Close: "1.5"}
			}
			source := candleSourceFunc(func(exchangeName, externalID string, window marketservice.CandleWindow) (marketservice.CandlePage, error) {
				if exchangeName != "OKX" || externalID != "BTC-USDT" || window.Interval != tc.interval {
					t.Fatalf("unexpected source request: %s %s %+v", exchangeName, externalID, window)
				}
				if !window.From.Equal(window.To.Add(-tc.span)) {
					t.Fatalf("unexpected window: %+v", window)
				}
				switch {
				case window.To.Equal(firstTo):
					return marketservice.CandlePage{
						Candles:  []marketservice.Candle{candleAt(window.From)},
						HasOlder: true,
					}, nil
				case window.To.Equal(firstFrom):
					return marketservice.CandlePage{HasOlder: true}, nil
				case window.To.Equal(lastTo):
					return marketservice.CandlePage{Candles: []marketservice.Candle{candleAt(window.From)}}, nil
				default:
					t.Fatalf("unexpected upper bound: %v", window.To)
					return marketservice.CandlePage{}, nil
				}
			})
			query := marketQuery + tc.mode + "&before_ms="
			res := request(source, query+fmt.Sprint(firstTo.UnixMilli()))
			want := fmt.Sprintf(`{"interval":%q,"candles":[{"open_time_ms":%d,"open":"1.00001","high":"2","low":"0.99","close":"1.5"}],"next_before_ms":%d}`,
				tc.interval, firstFrom.UnixMilli(), firstFrom.UnixMilli())
			if res.Code != http.StatusOK || strings.TrimSpace(res.Body.String()) != want {
				t.Fatalf("got %d %s, want 200 %s", res.Code, res.Body, want)
			}
			res = request(source, query+fmt.Sprint(firstFrom.UnixMilli()))
			want = fmt.Sprintf(`{"interval":%q,"candles":[],"next_before_ms":%d}`, tc.interval, lastTo.UnixMilli())
			if res.Code != http.StatusOK || strings.TrimSpace(res.Body.String()) != want {
				t.Fatalf("got %d %s, want 200 %s", res.Code, res.Body, want)
			}
			res = request(source, query+fmt.Sprint(lastTo.UnixMilli()))
			want = fmt.Sprintf(`{"interval":%q,"candles":[{"open_time_ms":%d,"open":"1.00001","high":"2","low":"0.99","close":"1.5"}],"next_before_ms":null}`,
				tc.interval, lastTo.Add(-tc.span).UnixMilli())
			if res.Code != http.StatusOK || strings.TrimSpace(res.Body.String()) != want {
				t.Fatalf("got %d %s, want 200 %s", res.Code, res.Body, want)
			}
		})
	}
}
