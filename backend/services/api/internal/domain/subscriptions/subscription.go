package subscriptions

import (
	"context"
	"errors"
	"time"

	"marketmind/api/pkg/alerts"
)

var ErrNotFound = errors.New("subscription not found")

type Subscription struct {
	ID           int64
	BaseAsset    string
	QuoteAsset   string
	ExchangeName string
	Price        *string
}

type Detail struct {
	Subscription
	ExchangeID      int32
	ExternalID      string
	UpdatedAt       time.Time
	SubscriberCount int64
	Alerts          []Alert
}

type MarketReference struct {
	Exchange   Exchange
	ExternalID string
	QuoteAsset string
}

type Alert struct {
	ID             int64
	Type           alerts.Kind
	Value          string
	Direction      alerts.Direction
	ReferencePrice string
	TargetPrice    string
	IsActive       bool
}

type PopularCoins struct {
	BaseAsset  string
	QuoteAsset string
	Count      int64
}

type Repository interface {
	List(ctx context.Context, telegramUserID int64, limit int, offset int64) ([]Subscription, error)
	Get(ctx context.Context, telegramUserID, subscriptionID int64) (Detail, error)
	Delete(ctx context.Context, telegramUserID, subscriptionID int64) error
}
