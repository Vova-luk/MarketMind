package alerts

import "time"

type AlertStats struct {
	AlertID         int64
	SubscriptionID  int64
	BaseAsset       string
	QuoteAsset      string
	ExchangeName    string
	Type            string
	Direction       string
	Value           string
	TriggerCount    int64
	LastTriggeredAt *time.Time
}
