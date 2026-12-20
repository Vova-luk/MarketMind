package application

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	domain "marketmind/api/internal/domain/subscriptions"
	subscriptionhandlers "marketmind/api/internal/handlers/subscriptions"
	userhandlers "marketmind/api/internal/handlers/users"
	subscriptionservice "marketmind/api/internal/service/subscriptions"
)

func TestPopularCoinsRoute(t *testing.T) {
	const botToken = "test-token"
	const path = "/api/v1/analytics/popular-coins"
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	store := &subscriptionAddStore{popularCoins: []domain.PopularCoins{
		{BaseAsset: "BTC", QuoteAsset: "USDT", Count: 21},
		{BaseAsset: "ETH", QuoteAsset: "USDT", Count: 15},
		{BaseAsset: "SOL", QuoteAsset: "USDT", Count: 9},
	}}
	handler := subscriptionhandlers.NewHandler(nil, subscriptionservice.NewService(store, 10), nil, nil, logger)
	router := NewRouter(logger, botToken, userhandlers.NewHandler(registerUserStub(nil), logger), nil, handler, nil, nil)

	request := func(auth string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	if rec := request(""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated request returned %d", rec.Code)
	}
	auth := signedTelegramHeader(botToken, 123)
	rec := request(auth)
	want := `{"items":[{"base_asset":"BTC","quote_asset":"USDT","subscriber_count":21},{"base_asset":"ETH","quote_asset":"USDT","subscriber_count":15},{"base_asset":"SOL","quote_asset":"USDT","subscriber_count":9}]}`
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != want {
		t.Fatalf("unexpected ranking response: %d %s", rec.Code, rec.Body)
	}

	store.popularCoins = nil
	rec = request(auth)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"items":[]}` {
		t.Fatalf("unexpected empty response: %d %s", rec.Code, rec.Body)
	}
}
