//go:build integration

package integration

import (
	"context"
	"slices"
	"testing"
	"time"
)

func TestIT20_CandleHistoryNavigation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	dayMS := candleDay.Milliseconds()
	newerStart := candleFixtureStartMS + dayMS
	fixture := setupBybitCandleTest(t, ctx, candleHistoryFixture{
		StartMS: candleFixtureStartMS, EndMS: newerStart + dayMS,
	})
	newer := getCandlePage(t, ctx, fixture.api, candlesPath(fixture.subscriptionID, "1d", newerStart))
	wantNewer := candleWindow{StartMS: newerStart, WindowMS: dayMS, Interval: "5m", HasOlder: true}
	if newer.candleWindow != wantNewer {
		t.Fatalf("newer window: got %+v, want %+v", newer.candleWindow, wantNewer)
	}
	assertCandleTimes(t, newer.Candles, newerStart, candleStep, 288)

	olderStart := newer.StartMS - newer.WindowMS
	older := getCandlePage(t, ctx, fixture.api, candlesPath(fixture.subscriptionID, "1d", olderStart))
	wantOlder := candleWindow{StartMS: candleFixtureStartMS, WindowMS: dayMS, Interval: "5m"}
	if older.candleWindow != wantOlder {
		t.Fatalf("oldest window: got %+v, want %+v", older.candleWindow, wantOlder)
	}
	assertCandleTimes(t, older.Candles, candleFixtureStartMS, candleStep, 288)

	returnPath := candlesPath(fixture.subscriptionID, "1d", older.StartMS+older.WindowMS)
	returned := getCandlePage(t, ctx, fixture.api, returnPath)
	if returned.candleWindow != newer.candleWindow || !slices.Equal(returned.Candles, newer.Candles) {
		t.Fatal("returning to the newer window returned different candle history")
	}
}
