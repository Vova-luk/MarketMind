package okx

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"marketmind/exchange-data/internal/domain"
)

func historicPayload(t *testing.T, rows any) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{"code": "0", "data": rows})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func historicResponse(t *testing.T, status int, data string) (*OKXClient, *trackedBody) {
	t.Helper()
	client := testClient()
	client.maxAttempts = 1
	body := &trackedBody{Reader: strings.NewReader(data)}
	client.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: body, Request: r}, nil
	})
	return client, body
}

func TestGetHistoricalDataRequestAndCandles(t *testing.T) {
	start := time.UnixMilli(1700000000123).In(time.FixedZone("UTC+3", 3*60*60))
	end := time.UnixMilli(1700100000456)
	for _, tc := range []struct {
		name       string
		start, end *time.Time
	}{
		{name: "latest"}, {name: "start_only", start: &start},
		{name: "end_only", end: &end}, {name: "both_bounds", start: &start, end: &end},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := historicPayload(t, [][]string{
				{"1700000300123", "0.00000002", "0.00000004", "0.00000001", "0.00000003", "10", "20", "20", "1"},
				{"1700000000123", "65000.50000000", "66000.12345678", "64000.00000001", "65500.25000000", "10", "20", "20", "1"},
			})
			client, body := historicResponse(t, http.StatusOK, data)
			transport := client.client.Transport
			type contextKey struct{}
			ctx := context.WithValue(t.Context(), contextKey{}, "caller")
			calls := 0
			client.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != http.MethodGet || r.URL.Path != "/api/v5/market/history-candles" || r.URL.Host != "okx.example" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
				}
				if r.Context().Value(contextKey{}) != "caller" {
					t.Error("caller context was lost")
				}
				want := url.Values{"instId": {"BTC-USDT"}, "bar": {"1H"}, "limit": {"288"}}
				if tc.start != nil {
					want.Set("before", "1700000000122")
				}
				if tc.end != nil {
					want.Set("after", "1700100000457")
				}
				if got := r.URL.Query(); !reflect.DeepEqual(got, want) {
					t.Errorf("query: got %v, want %v", got, want)
				}
				return transport.RoundTrip(r)
			})
			got, err := client.GetHistoricalData(ctx, domain.CandlesQuery{
				Symbol: "BTC-USDT", Interval: "1H", Limit: 288, StartTime: tc.start,
			})
			if err != nil {
				t.Fatal(err)
			}
			want := []domain.Candle{
				{Time: time.UnixMilli(1700000000123).UTC(), Open: "65000.50000000", High: "66000.12345678", Low: "64000.00000001", Close: "65500.25000000"},
				{Time: time.UnixMilli(1700000300123).UTC(), Open: "0.00000002", High: "0.00000004", Low: "0.00000001", Close: "0.00000003"},
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("candles: got %+v, want %+v in ascending order", got, want)
			}
			if calls != 1 || !body.closed {
				t.Errorf("HTTP calls=%d, body closed=%t", calls, body.closed)
			}
		})
	}
}

func TestGetHistoricalDataEmptyList(t *testing.T) {
	client, body := historicResponse(t, http.StatusOK, historicPayload(t, [][]string{}))
	got, err := client.GetHistoricalData(t.Context(), domain.CandlesQuery{Symbol: "BTC-USDT", Interval: "1H", Limit: 168})
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("got %+v, err=%v; want an empty slice without error", got, err)
	}
	if !body.closed {
		t.Error("response body was not closed")
	}
}

func TestGetHistoricalDataRejectsInvalidResponses(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"invalid_json", `{`}, {"array_envelope", `[]`}, {"null_envelope", `null`}, {"empty_envelope", `{}`},

		{"missing_code", `{"data":[]}`},
		{"null_code", `{"code":null,"data":[]}`},
		{"wrong_code_type", `{"code":0,"data":[]}`},
		{"api_error", `{"code":"51000","msg":"Invalid parameters"}`},
		{"missing_data", `{"code":"0"}`},
		{"null_data", `{"code":"0","data":null}`},
		{"wrong_data_type", `{"code":"0","data":{}}`},

		{"short_candle", historicPayload(t, [][]string{{"1700000000000", "1"}})},
		{"null_candle", historicPayload(t, []any{nil})},
		{"empty_timestamp", historicPayload(t, [][]string{{"", "1", "2", "0.5", "1.5"}})},
		{"bad_timestamp", historicPayload(t, [][]string{{"abc", "1", "2", "0.5", "1.5"}})},
		{"fractional_timestamp", historicPayload(t, [][]string{{"1700000000000.5", "1", "2", "0.5", "1.5"}})},
		{"overflow_timestamp", historicPayload(t, [][]string{{"9223372036854775808", "1", "2", "0.5", "1.5"}})},
		{"numeric_timestamp", historicPayload(t, [][]any{{1700000000000, "1", "2", "0.5", "1.5"}})},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, body := historicResponse(t, http.StatusOK, tc.body)
			got, err := client.GetHistoricalData(t.Context(), domain.CandlesQuery{Symbol: "BTC-USDT", Interval: "1H", Limit: 168})
			if err == nil || got != nil {
				t.Fatalf("got %+v, err=%v; want an error without a partial result", got, err)
			}
			if !body.closed {
				t.Error("response body was not closed on failure")
			}
		})
	}
}

func TestGetHistoricalDataRejectsInvalidPrices(t *testing.T) {
	for field, name := range []string{"open", "high", "low", "close"} {
		for _, value := range []any{nil, "", " ", "abc", "NaN", "Inf", "-Inf", "0", "-1", 123} {
			t.Run(name+"/"+stringValue(value), func(t *testing.T) {
				valid := []any{"1700000000000", "1", "2", "0.5", "1.5"}
				invalid := append([]any(nil), valid...)
				invalid[field+1] = value
				client, body := historicResponse(t, http.StatusOK, historicPayload(t, []any{valid, invalid}))
				got, err := client.GetHistoricalData(t.Context(), domain.CandlesQuery{Symbol: "BTC-USDT", Interval: "1H", Limit: 168})
				if err == nil || got != nil {
					t.Fatalf("got %+v, err=%v; want no partial history for invalid %s", got, err, name)
				}
				if !body.closed {
					t.Error("response body was not closed")
				}
			})
		}
	}
}

func stringValue(value any) string {
	data, _ := json.Marshal(value)
	return string(data)
}

func TestGetHistoricalDataHTTPFailures(t *testing.T) {
	for _, status := range []int{400, 429, 503} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			client, body := historicResponse(t, status, `unavailable`)
			got, err := client.GetHistoricalData(t.Context(), domain.CandlesQuery{Symbol: "BTC-USDT", Interval: "1H", Limit: 168})
			if err == nil || got != nil || !strings.Contains(err.Error(), strconv.Itoa(status)) {
				t.Fatalf("got %+v, err=%v; want HTTP %d failure", got, err, status)
			}
			if !body.closed {
				t.Error("HTTP error response was not closed")
			}
		})
	}
}

func TestGetHistoricalDataRetriesTemporaryFailure(t *testing.T) {
	client := testClient()
	client.maxAttempts, client.retryDelay = 2, 0
	data := historicPayload(t, [][]string{{"1700000000000", "1", "2", "0.5", "1.5"}})
	var bodies []*trackedBody
	client.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if len(bodies) > 0 && !bodies[len(bodies)-1].closed {
			t.Error("previous response was not closed before retry")
		}
		status, content := http.StatusServiceUnavailable, "unavailable"
		if len(bodies) == 1 {
			status, content = http.StatusOK, data
		}
		body := &trackedBody{Reader: strings.NewReader(content)}
		bodies = append(bodies, body)
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: body, Request: r}, nil
	})
	got, err := client.GetHistoricalData(t.Context(), domain.CandlesQuery{Symbol: "BTC-USDT", Interval: "1H", Limit: 168})
	if err != nil || len(got) != 1 || len(bodies) != 2 {
		t.Fatalf("got %+v, err=%v, attempts=%d", got, err, len(bodies))
	}
	for _, body := range bodies {
		if !body.closed {
			t.Error("response body was not closed")
		}
	}
}

func TestGetHistoricalDataPreservesTransportErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"transport", errors.New("connection unavailable")},
		{"cancellation", context.Canceled},
		{"deadline", context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := testClient()
			client.maxAttempts = 1
			client.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, tc.err })
			got, err := client.GetHistoricalData(t.Context(), domain.CandlesQuery{Symbol: "BTC-USDT", Interval: "1H", Limit: 168})
			if got != nil || !errors.Is(err, tc.err) {
				t.Fatalf("got %+v, err=%v; want wrapped error %v", got, err, tc.err)
			}
		})
	}
}

func TestGetHistoricalDataCancelledBeforeRequest(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	client := testClient()
	client.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		t.Error("cancelled call reached the transport")
		return nil, errors.New("unexpected request")
	})
	got, err := client.GetHistoricalData(ctx, domain.CandlesQuery{Symbol: "BTC-USDT", Interval: "1H", Limit: 168})
	if got != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("got %+v, err=%v; want context.Canceled", got, err)
	}
}

func TestGetHistoricalDataRejectsInvalidLimit(t *testing.T) {
	for _, limit := range []int{-1, 0, 301} {
		t.Run(strconv.Itoa(limit), func(t *testing.T) {
			client := testClient()
			client.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
				t.Error("invalid limit reached OKX")
				return nil, errors.New("unexpected request")
			})
			got, err := client.GetHistoricalData(t.Context(), domain.CandlesQuery{Symbol: "BTC-USDT", Interval: "1H", Limit: limit})
			if got != nil || err == nil {
				t.Fatalf("got %+v, err=%v; want invalid limit error", got, err)
			}
		})
	}
}
