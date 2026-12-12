package alerts

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	domain "marketmind/api/internal/domain/alerts"
)

// мб можно улучшить
func (r *Repository) ListAlertStats(ctx context.Context, telegramUserID int64, limit int, offset int64) ([]domain.AlertStats, error) {
	rows, err := r.pool.Query(ctx, `
		WITH owner AS (
			SELECT id
			FROM market_mind.users
			WHERE telegram_user_id = $1
		), trigger_stats AS (
			SELECT alert_id, COUNT(*) AS trigger_count, MAX(triggered_at) AS last_triggered_at
			FROM market_mind.alert_trigger
			WHERE user_id = (SELECT id FROM owner)
			GROUP BY alert_id
		)
		SELECT a.id, s.id, m.base_asset, m.quote_asset, e.name,
		       a.type, a.direction, a.value::text,
		       COALESCE(t.trigger_count, 0), t.last_triggered_at
		FROM market_mind.subscriptions AS s
		JOIN market_mind.alerts AS a ON a.subscription_id = s.id
		JOIN market_mind.markets AS m ON m.id = s.market_id
		JOIN market_mind.exchanges AS e ON e.id = m.exchange_id
		LEFT JOIN trigger_stats AS t ON t.alert_id = a.id
		WHERE s.user_id = (SELECT id FROM owner)
		ORDER BY t.last_triggered_at DESC NULLS LAST, a.id
		LIMIT $2 OFFSET $3
	`, telegramUserID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("query alert statistics: %w", err)
	}

	stats, err := pgx.CollectRows(rows, pgx.RowToStructByPos[domain.AlertStats])
	if err != nil {
		return nil, fmt.Errorf("read alert statistics: %w", err)
	}

	return stats, nil
}
