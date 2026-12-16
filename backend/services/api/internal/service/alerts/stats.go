package alerts

import (
	"context"
	"fmt"
	"time"

	"marketmind/api/pkg/alerts"
)

type StatsItem struct {
	AlertID         int64
	SubscriptionID  int64
	Name            string
	TriggerCount    int64
	LastTriggeredAt *time.Time
}

func (s *Service) ListStats(ctx context.Context, telegramUserID int64, limit int, offset int64) ([]StatsItem, error) {
	stats, err := s.repository.ListAlertStats(ctx, telegramUserID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list user's alert statistics: %w", err)
	}

	items := make([]StatsItem, 0, len(stats))
	for _, alert := range stats {
		operator := "≥"
		if alert.Direction == string(alerts.LessOrEqual) {
			operator = "≤"
		}

		condition := alert.Value + " " + alert.QuoteAsset
		if alert.Type == string(alerts.Percent) {
			condition = alert.Value + "%"
		}

		items = append(items, StatsItem{
			AlertID:         alert.AlertID,
			SubscriptionID:  alert.SubscriptionID,
			Name:            fmt.Sprintf("%s/%s · %s · %s %s", alert.BaseAsset, alert.QuoteAsset, alert.ExchangeName, operator, condition),
			TriggerCount:    alert.TriggerCount,
			LastTriggeredAt: alert.LastTriggeredAt,
		})
	}

	return items, nil
}
