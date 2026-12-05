package app

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"marketmind/gen/go/exchangedata"
)

func TestCandlesThroughGRPC(t *testing.T) {
	type testCase struct {
		name     string
		request  *exchangedata.GetCandlesRequest
		response *exchangedata.GetCandlesResponse
	}
	var cases []testCase
	responses := make(map[string]string)
	to := time.Date(2025, time.January, 2, 0, 0, 0, 0, time.UTC).UnixMilli()
	for i, mode := range []struct {
		interval exchangedata.CandleInterval
		step     time.Duration
		count    int
	}{
		{exchangedata.CandleInterval_CANDLE_INTERVAL_5_MINUTES, 5 * time.Minute, 288},
		{exchangedata.CandleInterval_CANDLE_INTERVAL_1_HOUR, time.Hour, 168},
		{exchangedata.CandleInterval_CANDLE_INTERVAL_4_HOURS, 4 * time.Hour, 180},
	} {
		step := mode.step.Milliseconds()
		from := to - int64(mode.count)*step
		last := to - step
		for _, exchange := range []struct {
			name, symbol string
			intervals    [3]string
			window       string
			lookback     string
		}{
			{"Binance", "BTCUSDT", [3]string{"5m", "1h", "4h"},
				"/api/v3/klines?endTime=%[4]d&interval=%[2]s&limit=%[5]d&startTime=%[3]d&symbol=%[1]s",
				"/api/v3/klines?endTime=%d&interval=%s&limit=1&symbol=%s"},
			{"Bybit", "BTCUSDT", [3]string{"5", "60", "240"},
				"/v5/market/kline?category=spot&end=%[4]d&interval=%[2]s&limit=%[5]d&start=%[3]d&symbol=%[1]s",
				"/v5/market/kline?category=spot&end=%d&interval=%s&limit=1&symbol=%s"},
			{"OKX", "BTC-USDT", [3]string{"5m", "1H", "4H"},
				"/api/v5/market/history-candles?after=%[4]d&bar=%[2]s&before=%[3]d&instId=%[1]s&limit=%[5]d",
				"/api/v5/market/history-candles?after=%d&bar=%s&instId=%s&limit=1"},
		} {
			start, end := from, to-1
			if exchange.name == "OKX" {
				start, end = from-1, to
			}
			window := fmt.Sprintf(exchange.window, exchange.symbol, exchange.intervals[i], start, end, mode.count)
			lookback := fmt.Sprintf(exchange.lookback, start-1, exchange.intervals[i], exchange.symbol)
			if exchange.name == "OKX" {
				lookback = fmt.Sprintf(exchange.lookback, from, exchange.intervals[i], exchange.symbol)
			}
			var want []*exchangedata.Candle
			hasOlder := exchange.name != "Binance"
			emptyWindow := exchange.name == "Bybit" && i == 0
			switch exchange.name {
			case "Binance":
				row := func(ms int64) string { return fmt.Sprintf(`[%d,"1.00001","2","0.99","1.5"]`, ms) }
				responses[window] = "[" + strings.Join([]string{row(last), row(from), row(from), row(to)}, ",") + "]"
				responses[lookback] = `[]`
			case "Bybit":
				if emptyWindow {
					// An empty window still has a previous page across a gap in history.
					responses[window] = `{"retCode":0,"result":{"list":[]}}`
				} else {
					responses[window] = fmt.Sprintf(`{"retCode":0,"result":{"list":[["%d","1.00001","2","0.99","1.5"],["%d","1.00001","2","0.99","1.5"]]}}`, last, from)
				}
				responses[lookback] = fmt.Sprintf(`{"retCode":0,"result":{"list":[["%d","1.00001","2","0.99","1.5"]]}}`, from-2*step)
			case "OKX":
				responses[window] = fmt.Sprintf(`{"code":"0","data":[["%d","1.00001","2","0.99","1.5","1","1","1","1"],["%d","1.00001","2","0.99","1.5","1","1","1","0"],["%d","1.00001","2","0.99","1.5","1","1","1","1"]]}`, last, from+step, from)
				responses[lookback] = fmt.Sprintf(`{"code":"0","data":[["%d","1.00001","2","0.99","1.5","1","1","1","1"]]}`, from-step)
			}
			if !emptyWindow {
				for _, open := range []int64{from, last} {
					want = append(want, &exchangedata.Candle{OpenTimeMs: open, Open: "1.00001", High: "2", Low: "0.99", Close: "1.5"})
				}
			}
			cases = append(cases, testCase{
				name: exchange.name + "/" + exchange.intervals[i],
				request: &exchangedata.GetCandlesRequest{
					ExchangeName: exchange.name, ExternalId: exchange.symbol, Interval: mode.interval, FromMs: from, ToMs: to,
				},
				response: &exchangedata.GetCandlesResponse{Candles: want, HasOlder: hasOlder},
			})
		}
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if payload, ok := responses[r.URL.RequestURI()]; ok && r.Method == http.MethodGet {
			_, _ = io.WriteString(w, payload)
			return
		}
		t.Errorf("unexpected exchange request: %s %s", r.Method, r.URL)
		w.WriteHeader(http.StatusBadRequest)
	}))
	t.Cleanup(upstream.Close)
	ctx, conn := startTestExchangeData(t, upstream.URL)
	client := exchangedata.NewMarketCandlesServiceClient(conn)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := client.GetCandles(ctx, tc.request, grpc.WaitForReady(true))
			if err != nil || !proto.Equal(got, tc.response) {
				t.Fatalf("got response %v, error %v, want %v", got, err, tc.response)
			}
		})
	}
	invalid := proto.CloneOf(cases[0].request)
	invalid.ToMs++
	if _, err := client.GetCandles(ctx, invalid); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("misaligned window returned %v", err)
	}
}
