package binance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"marketmind/exchange-data/internal/adapters/outbound/crypto_exchanges/binance/dto"
	"marketmind/exchange-data/internal/config"
)

func TestGetHistoricalData(t *testing.T) {
	start := time.UnixMilli(1700000000123).In(time.FixedZone("UTC+3", 3*60*60))
	end := time.UnixMilli(1700100000456)
	for _, tc := range []struct {
		name       string
		start, end *time.Time
	}{
		{name: "latest"},
		{name: "start_only", start: &start},
		{name: "end_only", end: &end},
		{name: "both_bounds", start: &start, end: &end},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != http.MethodGet || r.URL.Path != "/api/v3/klines" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
				}
				wantQuery := url.Values{"symbol": {"BTCUSDT"}, "interval": {"5m"}, "limit": {"288"}}
				if tc.start != nil {
					wantQuery.Set("startTime", "1700000000123")
				}
				if tc.end != nil {
					wantQuery.Set("endTime", "1700100000456")
				}
				if got := r.URL.Query(); !reflect.DeepEqual(got, wantQuery) {
					t.Errorf("query: got %v, want %v", got, wantQuery)
				}
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, `[
					[1700000000123,"65000.50000000","66000.12345678","64000.00000001","65500.25000000","12",1700000300122,"123",42,"1","2","0"],
					[1700000300123,"0.00000002","0.00000004","0.00000001","0.00000003","99",1700000600122,"456",7,"3","4","0"]
				]`)
			}))
			defer server.Close()
			client := NewBinanceClient(config.ExchangeConfig{
				BaseURL: server.URL + "/", Timeout: time.Second, MaxAttempts: 1,
			}, nil)

			got, err := client.GetHistoricalData(t.Context(), CandlesQuery{
				Symbol: "BTCUSDT", Interval: "5m", Limit: 288, StartTime: tc.start, EndTime: tc.end,
			})
			if err != nil {
				t.Fatal(err)
			}
			want := []dto.BinanceHistoricData{
				{Time: time.UnixMilli(1700000000123).UTC(), Open: "65000.50000000", High: "66000.12345678", Low: "64000.00000001", Close: "65500.25000000"},
				{Time: time.UnixMilli(1700000300123).UTC(), Open: "0.00000002", High: "0.00000004", Low: "0.00000001", Close: "0.00000003"},
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("candles: got %+v, want %+v", got, want)
			}
			if calls.Load() != 1 {
				t.Errorf("HTTP calls: got %d, want 1", calls.Load())
			}
		})
	}
}

func TestGetHistoricalDataEmptyResponse(t *testing.T) {
	client, body := stubClient(t, http.StatusOK, `[]`, nil)
	got, err := client.GetHistoricalData(t.Context(), CandlesQuery{Symbol: "BTCUSDT", Interval: "1h", Limit: 168})
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty history: got %+v, err=%v; want an empty slice without error", got, err)
	}
	if !body.closed {
		t.Error("response body was not closed")
	}
}

func TestGetHistoricalDataRejectsMalformedResponse(t *testing.T) {
	for _, tc := range []struct {
		name, body, errorPart string
	}{
		{"invalid_json", `[`, "get historical data"},
		{"wrong_root_type", `{}`, "get historical data"},
		{"short_candle", `[[1700000000000,"1","2","0.5"]]`, "expected at least 5 fields"},
		{"null_candle", `[null]`, "expected at least 5 fields"},
		{"string_timestamp", `[["1700000000000","1","2","0.5","1.5"]]`, "timestamp"},
		{"fractional_timestamp", `[[1700000000000.5,"1","2","0.5","1.5"]]`, "timestamp"},
		{"overflow_timestamp", `[[9223372036854775808,"1","2","0.5","1.5"]]`, "timestamp"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, body := stubClient(t, http.StatusOK, tc.body, nil)
			got, err := client.GetHistoricalData(t.Context(), CandlesQuery{Symbol: "BTCUSDT", Interval: "1h", Limit: 168})
			if err == nil || !strings.Contains(err.Error(), tc.errorPart) || got != nil {
				t.Fatalf("got %+v, err=%v; want nil result and error containing %q", got, err, tc.errorPart)
			}
			if !body.closed {
				t.Error("response body was not closed on decode failure")
			}
		})
	}
}

func TestGetHistoricalDataRejectsInvalidPrices(t *testing.T) {
	for field, name := range []string{"open", "high", "low", "close"} {
		for _, tc := range []struct {
			name  string
			value any
		}{
			{"null", nil}, {"empty", ""}, {"whitespace", " "}, {"text", "abc"},
			{"zero", "0"}, {"negative", "-1"}, {"nan", "NaN"}, {"infinity", "Inf"},
			{"wrong_type", 123},
		} {
			t.Run(name+"/"+tc.name, func(t *testing.T) {
				valid := []any{1700000000000, "1", "2", "0.5", "1.5"}
				invalid := append([]any(nil), valid...)
				invalid[field+1] = tc.value
				data, err := json.Marshal([]any{valid, invalid})
				if err != nil {
					t.Fatal(err)
				}
				client, body := stubClient(t, http.StatusOK, string(data), nil)
				got, err := client.GetHistoricalData(t.Context(), CandlesQuery{Symbol: "BTCUSDT", Interval: "1h", Limit: 168})
				if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("candle 1 field %d", field+1)) || got != nil {
					t.Fatalf("got %+v, err=%v; want no partial result and error identifying invalid candle and field", got, err)
				}
				if !body.closed {
					t.Error("response body was not closed")
				}
			})
		}
	}
}

func TestGetHistoricalDataHTTPError(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			client, body := stubClient(t, status, `{"code":-1121,"msg":"Invalid symbol."}`, nil)
			got, err := client.GetHistoricalData(t.Context(), CandlesQuery{Symbol: "BTCUSDT", Interval: "1h", Limit: 168})
			if err == nil || !strings.Contains(err.Error(), strconv.Itoa(status)) || got != nil {
				t.Fatalf("got %+v, err=%v; want nil result and HTTP %d error", got, err, status)
			}
			if !body.closed {
				t.Error("HTTP error response body was not closed")
			}
		})
	}
}

func TestGetHistoricalDataPreservesTransportError(t *testing.T) {
	client := newRetryTestClient(1, 0)
	want := errors.New("connection unavailable")
	client.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, want })
	got, err := client.GetHistoricalData(t.Context(), CandlesQuery{Symbol: "BTCUSDT", Interval: "1h", Limit: 168})
	if !errors.Is(err, want) || got != nil {
		t.Fatalf("got %+v, err=%v; want wrapped transport error %v", got, err, want)
	}
}

func TestGetHistoricalDataCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cancel()
		<-r.Context().Done()
	}))
	defer server.Close()
	client := NewBinanceClient(config.ExchangeConfig{BaseURL: server.URL, Timeout: time.Second, MaxAttempts: 1}, nil)
	got, err := client.GetHistoricalData(ctx, CandlesQuery{Symbol: "BTCUSDT", Interval: "1h", Limit: 168})
	if !errors.Is(err, context.Canceled) || got != nil {
		t.Fatalf("got %+v, err=%v; want nil result and context.Canceled", got, err)
	}
}
