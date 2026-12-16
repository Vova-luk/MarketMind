//go:build integration || smoke

package integration

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"marketmind-tests/internal/testutil"
)

func TestIT18_CandlesFromSubscriptionExchange(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	env := testutil.New(t, ctx)
	stub := testutil.ClientFromEnv(t, "TEST_BYBIT_STUB_URL")
	cases := []struct {
		market   marketFixture
		interval string
		want     candle
	}{
		{
			market:   spotMarket(binance, "BTC", "65000.125"),
			interval: "5m",
			want: candle{OpenTimeMS: candleFixtureStartMS, Open: "65000.125",
				High: "65100.25", Low: "64900.5", Close: "65050.75"},
		},
		{
			market:   spotMarket(bybit, "BTC", firstBybitCandle.Open),
			interval: "5",
			want:     firstBybitCandle,
		},
		{
			market: marketFixture{Exchange: okx, ExternalID: "BTC-USDT",
				BaseAsset: "BTC", QuoteAsset: "USDT", Price: "67000.125"},
			interval: "5m",
			want: candle{OpenTimeMS: candleFixtureStartMS, Open: "67000.125",
				High: "67100.25", Low: "66900.5", Close: "67050.75"},
		},
	}
	for i, tc := range cases {
		cases[i].market = seedMarket(t, ctx, env.DB, tc.market)
		seedCandleHistory(t, ctx, stub, candleStubPath(tc.market), candleHistoryFixture{
			StartMS: candleFixtureStartMS, EndMS: candleFixtureStartMS + candleStep.Milliseconds(),
		})
	}
	user := env.RegisterUser(t, ctx)
	for _, tc := range cases {
		t.Run(tc.market.Exchange.name, func(t *testing.T) {
			subscription := addSubscription(t, ctx, user, tc.market)
			path := candlesPath(subscription.ID, "1d", candleFixtureStartMS)
			page := getCandlePage(t, ctx, user.API, path)
			if !slices.Equal(page.Candles, []candle{tc.want}) {
				t.Fatalf("candles for %s: got %+v, want [%+v]", tc.market.ExternalID, page.Candles, tc.want)
			}
		})
	}

	type candleRequest struct {
		Interval string `json:"interval"`
		BeforeMS int64  `json:"before_ms"`
		Limit    int    `json:"limit"`
	}
	for _, tc := range cases {
		var requests []candleRequest
		stub.RequestJSON(t, ctx, http.MethodGet, candleStubPath(tc.market), nil, http.StatusOK, &requests)
		want := []candleRequest{
			{Interval: tc.interval, BeforeMS: candleFixtureStartMS + candleDay.Milliseconds(), Limit: 288},
			{Interval: tc.interval, BeforeMS: candleFixtureStartMS, Limit: 1},
		}
		if !slices.Equal(requests, want) {
			t.Errorf("%s %s candle requests: got %+v, want %+v", tc.market.Exchange.name, tc.market.ExternalID, requests, want)
		}
	}
}
