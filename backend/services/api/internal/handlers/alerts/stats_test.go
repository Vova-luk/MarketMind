package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	domain "marketmind/api/internal/domain/alerts"
	service "marketmind/api/internal/service/alerts"
	"marketmind/api/internal/utils/requestctx"
)

type alertStatsRepositoryStub struct {
	list func(context.Context, int64, int, int64) ([]domain.AlertStats, error)
}

func (s alertStatsRepositoryStub) BeginSubscription(context.Context, int64, int64) (domain.Subscription, domain.Transaction, error) {
	return domain.Subscription{}, nil, errors.New("unexpected alert write")
}

func (s alertStatsRepositoryStub) ListAlertStats(ctx context.Context, userID int64, limit int, offset int64) ([]domain.AlertStats, error) {
	return s.list(ctx, userID, limit, offset)
}

func TestStatsReturnsCountsAndLastTriggerTime(t *testing.T) {
	last := time.Date(2026, 12, 12, 11, 32, 0, 0, time.UTC)
	reader := alertStatsRepositoryStub{list: func(_ context.Context, userID int64, limit int, offset int64) ([]domain.AlertStats, error) {
		if userID != 123 || limit != 3 || offset != 2 {
			t.Fatalf("unexpected query arguments: user=%d, limit=%d, offset=%d", userID, limit, offset)
		}
		return []domain.AlertStats{
			{AlertID: 42, SubscriptionID: 7, BaseAsset: "BTC", QuoteAsset: "USDT", ExchangeName: "Binance", Type: "price", Direction: "gte", Value: "70000", TriggerCount: 3, LastTriggeredAt: &last},
			{AlertID: 43, SubscriptionID: 8, BaseAsset: "ETH", QuoteAsset: "USDT", ExchangeName: "Bybit", Type: "percent", Direction: "lte", Value: "-5"},
			{AlertID: 44},
		}, nil
	}}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/analytics/alerts?page=2&page_size=2", nil)
	req = req.WithContext(requestctx.WithTelegramUserID(req.Context(), 123))
	rec := httptest.NewRecorder()
	NewHandler(service.NewService(reader, 0, 0), nil, nil).Stats(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
	}
	var response struct {
		Items    []alertStatsResponse `json:"items"`
		NextPage *int                 `json:"next_page"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Items) != 2 || response.NextPage == nil || *response.NextPage != 3 {
		t.Fatalf("unexpected page: %+v", response)
	}
	first, second := response.Items[0], response.Items[1]
	if first.AlertID != 42 || first.SubscriptionID != 7 || first.Name != "BTC/USDT · Binance · ≥ 70000 USDT" ||
		first.TriggerCount != 3 || first.LastTriggeredAt == nil || !first.LastTriggeredAt.Equal(last) {
		t.Fatalf("unexpected alert with triggers: %+v", first)
	}
	if second.AlertID != 43 || second.Name != "ETH/USDT · Bybit · ≤ -5%" ||
		second.TriggerCount != 0 || second.LastTriggeredAt != nil {
		t.Fatalf("unexpected alert without triggers: %+v", second)
	}
}

func TestStatsRequestOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name     string
		query    string
		userID   int64
		status   int
		wantBody string
		queryDB  bool
		dbError  error
	}{
		{name: "unauthenticated", status: http.StatusUnauthorized, wantBody: "TELEGRAM_AUTH_INVALID"},
		{name: "invalid page", query: "?page=0", userID: 123, status: http.StatusBadRequest, wantBody: "VALIDATION_ERROR"},
		{name: "empty history", userID: 123, status: http.StatusOK, wantBody: `"items":[],"next_page":null`, queryDB: true},
		{name: "repository error", userID: 123, status: http.StatusInternalServerError, wantBody: "INTERNAL_ERROR", queryDB: true, dbError: errors.New("db unavailable")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			reader := alertStatsRepositoryStub{list: func(context.Context, int64, int, int64) ([]domain.AlertStats, error) {
				calls++
				return nil, tc.dbError
			}}
			req := httptest.NewRequest(http.MethodGet, "/api/v1/analytics/alerts"+tc.query, nil)
			if tc.userID != 0 {
				req = req.WithContext(requestctx.WithTelegramUserID(req.Context(), tc.userID))
			}
			rec := httptest.NewRecorder()
			NewHandler(service.NewService(reader, 0, 0), nil, slog.New(slog.NewTextHandler(io.Discard, nil))).Stats(rec, req)
			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.wantBody) {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body)
			}
			if (calls == 1) != tc.queryDB || calls > 1 {
				t.Fatalf("unexpected repository calls: %d", calls)
			}
		})
	}
}
