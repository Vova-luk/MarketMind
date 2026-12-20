package subscriptions

import (
	"time"

	domainsubscriptions "marketmind/api/internal/domain/subscriptions"
	marketservice "marketmind/api/internal/service/markets"
	"marketmind/api/pkg/alerts"
	"marketmind/utils/priceformat"
)

type subscriptionResponse struct {
	ID           int64   `json:"subscription_id,string"`
	BaseAsset    string  `json:"base_asset"`
	QuoteAsset   string  `json:"quote_asset"`
	ExchangeName string  `json:"exchange_name"`
	Price        *string `json:"price"`
	PriceExact   *string `json:"price_exact"`
}

type detailResponse struct {
	subscriptionResponse
	ExchangeID      int32           `json:"exchange_id"`
	ExternalID      string          `json:"external_id"`
	UpdatedAt       time.Time       `json:"updated_at"`
	SubscriberCount int64           `json:"subscriber_count"`
	Alerts          []alertResponse `json:"alerts"`
}

type candleResponse struct {
	OpenTimeMS int64  `json:"open_time_ms"`
	Open       string `json:"open"`
	High       string `json:"high"`
	Low        string `json:"low"`
	Close      string `json:"close"`
}

type forecastResponse struct {
	Horizon    string           `json:"horizon"`
	Interval   string           `json:"interval"`
	AsOf       time.Time        `json:"as_of"`
	QuoteAsset string           `json:"quote_asset"`
	Model      string           `json:"model"`
	History    []candleResponse `json:"history"`
	Forecast   []candleResponse `json:"forecast"`
}

func toCandleResponses(items []marketservice.Candle) []candleResponse {
	candles := make([]candleResponse, 0, len(items))
	for _, item := range items {
		candles = append(candles, candleResponse{
			OpenTimeMS: item.OpenTime.UnixMilli(),
			Open:       item.Open, High: item.High, Low: item.Low, Close: item.Close,
		})
	}
	return candles
}

type popularCoinResponse struct {
	BaseAsset       string `json:"base_asset"`
	QuoteAsset      string `json:"quote_asset"`
	SubscriberCount int64  `json:"subscriber_count"`
}

type alertResponse struct {
	ID             int64            `json:"alert_id,string"`
	Type           alerts.Kind      `json:"type"`
	Value          string           `json:"value"`
	Direction      alerts.Direction `json:"direction"`
	ReferencePrice string           `json:"reference_price"`
	TargetPrice    string           `json:"target_price"`
	IsActive       bool             `json:"is_active"`
}

func toSubscriptionResponse(subscription domainsubscriptions.Subscription) subscriptionResponse {
	return subscriptionResponse{
		ID:           subscription.ID,
		BaseAsset:    subscription.BaseAsset,
		QuoteAsset:   subscription.QuoteAsset,
		ExchangeName: subscription.ExchangeName,
		Price:        priceformat.OptionalTwoDecimals(subscription.Price),
		PriceExact:   subscription.Price,
	}
}

func toDetailResponse(detail domainsubscriptions.Detail) detailResponse {
	alerts := make([]alertResponse, 0, len(detail.Alerts))
	for _, alert := range detail.Alerts {
		response := alertResponse(alert)
		response.ReferencePrice = priceformat.TwoDecimals(response.ReferencePrice)
		response.TargetPrice = priceformat.TwoDecimals(response.TargetPrice)
		alerts = append(alerts, response)
	}
	return detailResponse{
		subscriptionResponse: toSubscriptionResponse(detail.Subscription),
		ExchangeID:           detail.ExchangeID,
		ExternalID:           detail.ExternalID,
		UpdatedAt:            detail.UpdatedAt.UTC(),
		SubscriberCount:      detail.SubscriberCount,
		Alerts:               alerts,
	}
}
