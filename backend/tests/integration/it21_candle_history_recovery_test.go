//go:build integration

package integration

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"
)

func TestIT21_CandleHistoryOutageAndRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	history := candleHistoryFixture{
		StartMS:     candleFixtureStartMS,
		EndMS:       candleFixtureStartMS + candleStep.Milliseconds(),
		Unavailable: true,
	}
	fixture := setupBybitCandleTest(t, ctx, history)
	path := candlesPath(fixture.subscriptionID, "1d", candleFixtureStartMS)
	var failure struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	fixture.api.RequestJSON(t, ctx, http.MethodGet, path, nil, http.StatusServiceUnavailable, &failure)
	if failure.Error.Code != "MARKET_CANDLES_UNAVAILABLE" {
		t.Fatalf("candle outage error code: got %q, want MARKET_CANDLES_UNAVAILABLE", failure.Error.Code)
	}

	history.Unavailable = false
	fixture.stub.RequestJSON(t, ctx, http.MethodPut, fixture.stubPath, history, http.StatusNoContent, nil)
	recovered := getCandlePage(t, ctx, fixture.api, path)
	want := candleWindow{StartMS: candleFixtureStartMS, WindowMS: candleDay.Milliseconds(), Interval: "5m"}
	if recovered.candleWindow != want || !slices.Equal(recovered.Candles, []candle{firstBybitCandle}) {
		t.Fatalf("candle history after recovery: got %+v, want window %+v with candle %+v", recovered, want, firstBybitCandle)
	}
}
