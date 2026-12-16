//go:build integration || smoke

package integration

import (
	"context"
	"testing"
	"time"
)

func TestIT19_CandlePeriods(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	fixture := setupBybitCandleTest(t, ctx, candleHistoryFixture{
		StartMS: candleFixtureStartMS, EndMS: candleFixtureStartMS + (30 * candleDay).Milliseconds(),
	})
	for _, tc := range []struct {
		period   string
		interval string
		window   time.Duration
		step     time.Duration
		count    int
	}{
		{period: "1d", interval: "5m", window: candleDay, step: candleStep, count: 288},
		{period: "7d", interval: "1h", window: 7 * candleDay, step: time.Hour, count: 168},
		{period: "30d", interval: "4h", window: 30 * candleDay, step: 4 * time.Hour, count: 180},
	} {
		t.Run(tc.period, func(t *testing.T) {
			path := candlesPath(fixture.subscriptionID, tc.period, candleFixtureStartMS)
			page := getCandlePage(t, ctx, fixture.api, path)
			want := candleWindow{
				StartMS: candleFixtureStartMS, WindowMS: tc.window.Milliseconds(), Interval: tc.interval,
			}
			if page.candleWindow != want {
				t.Fatalf("window: got %+v, want %+v", page.candleWindow, want)
			}
			assertCandleTimes(t, page.Candles, candleFixtureStartMS, tc.step, tc.count)
		})
	}
}
