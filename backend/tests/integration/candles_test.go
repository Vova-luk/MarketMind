//go:build integration || smoke

package integration

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"marketmind-tests/internal/testutil"
)

const (
	candleFixtureStartMS int64 = 1735776000000 // 2025-01-02 00:00 UTC
	candleDay                  = 24 * time.Hour
	candleStep                 = 5 * time.Minute
)

type candle struct {
	OpenTimeMS int64  `json:"open_time_ms"`
	Open       string `json:"open"`
	High       string `json:"high"`
	Low        string `json:"low"`
	Close      string `json:"close"`
}

var firstBybitCandle = candle{
	OpenTimeMS: candleFixtureStartMS,
	Open:       "66000.125",
	High:       "66100.25",
	Low:        "65900.5",
	Close:      "66050.75",
}

type candleWindow struct {
	StartMS  int64  `json:"start_ms"`
	WindowMS int64  `json:"window_ms"`
	Interval string `json:"interval"`
	HasOlder bool   `json:"has_older"`
}

type candlePage struct {
	candleWindow
	Candles []candle `json:"candles"`
}

type candleHistoryFixture struct {
	StartMS     int64 `json:"start_ms"`
	EndMS       int64 `json:"end_ms"`
	Unavailable bool  `json:"unavailable"`
}

func candleStubPath(market marketFixture) string {
	return "/candle-history/" + strings.ToLower(market.Exchange.name) + "/" + url.PathEscape(market.ExternalID)
}

func seedCandleHistory(t testing.TB, ctx context.Context, stub testutil.Client, path string, history candleHistoryFixture) {
	t.Helper()
	stub.RequestJSON(t, ctx, http.MethodPut, path, history, http.StatusNoContent, nil)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := stub.DoJSON(ctx, http.MethodDelete, path, nil, http.StatusNoContent, nil); err != nil {
			t.Errorf("remove candle fixture: %v", err)
		}
	})
}

type candleTest struct {
	api            testutil.Client
	stub           testutil.Client
	subscriptionID int64
	stubPath       string
}

func setupBybitCandleTest(t testing.TB, ctx context.Context, history candleHistoryFixture) candleTest {
	t.Helper()
	env := testutil.New(t, ctx)
	market := seedMarket(t, ctx, env.DB, spotMarket(bybit, "BTC", firstBybitCandle.Open))
	user := env.RegisterUser(t, ctx)
	subscription := addSubscription(t, ctx, user, market)
	stub := testutil.ClientFromEnv(t, "TEST_BYBIT_STUB_URL")
	path := candleStubPath(market)
	seedCandleHistory(t, ctx, stub, path, history)
	return candleTest{api: user.API, stub: stub, subscriptionID: subscription.ID, stubPath: path}
}

func candlesPath(subscriptionID int64, period string, startMS int64) string {
	return fmt.Sprintf("%s/%d/candles?range=%s&start_ms=%d", subscriptionsPath, subscriptionID, period, startMS)
}

func getCandlePage(t testing.TB, ctx context.Context, api testutil.Client, path string) candlePage {
	t.Helper()
	var page candlePage
	api.RequestJSON(t, ctx, http.MethodGet, path, nil, http.StatusOK, &page)
	return page
}

func assertCandleTimes(t testing.TB, candles []candle, startMS int64, step time.Duration, count int) {
	t.Helper()
	if len(candles) != count {
		t.Fatalf("got %d candles, want %d", len(candles), count)
	}
	for i, candle := range candles {
		want := startMS + int64(i)*step.Milliseconds()
		if candle.OpenTimeMS != want {
			t.Fatalf("candle %d opens at %d, want %d", i, candle.OpenTimeMS, want)
		}
	}
}
