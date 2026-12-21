package subscriptions

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	domainsubscriptions "marketmind/api/internal/domain/subscriptions"
	"marketmind/api/pkg/alerts"
)

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

const subscriptionColumns = `s.id, m.base_asset, m.quote_asset, e.name,
	CASE WHEN e.is_active THEN m.price::text END`

const subscriptionJoins = `
	FROM market_mind.subscriptions AS s
	JOIN market_mind.users AS u ON u.id = s.user_id
	JOIN market_mind.markets AS m ON m.id = s.market_id
	JOIN market_mind.exchanges AS e ON e.id = m.exchange_id
`

func (r *Repository) List(ctx context.Context, telegramUserID int64, limit int, offset int64) ([]domainsubscriptions.Subscription, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT `+subscriptionColumns+subscriptionJoins+`
		WHERE u.telegram_user_id = $1
		ORDER BY s.id
		LIMIT $2 OFFSET $3
	`, telegramUserID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("query user subscriptions: %w", err)
	}
	subscriptions, err := pgx.CollectRows(rows, pgx.RowToStructByPos[domainsubscriptions.Subscription])
	if err != nil {
		return nil, fmt.Errorf("read user subscriptions: %w", err)
	}
	return subscriptions, nil
}

func (r *Repository) Get(ctx context.Context, telegramUserID, subscriptionID int64) (domainsubscriptions.Detail, error) {
	return r.getDetail(ctx, telegramUserID, subscriptionID, nil, 0)
}

func (r *Repository) GetMarketReference(ctx context.Context, telegramUserID, subscriptionID int64) (domainsubscriptions.MarketReference, error) {
	var market domainsubscriptions.MarketReference
	err := r.pool.QueryRow(ctx, `
		SELECT e.name, e.is_active, m.external_id, m.quote_asset
		`+subscriptionJoins+`
		WHERE u.telegram_user_id = $1 AND s.id = $2
	`, telegramUserID, subscriptionID).Scan(&market.Exchange.Name, &market.Exchange.Active, &market.ExternalID, &market.QuoteAsset)
	if errors.Is(err, pgx.ErrNoRows) {
		return domainsubscriptions.MarketReference{}, domainsubscriptions.ErrNotFound
	}
	if err != nil {
		return domainsubscriptions.MarketReference{}, fmt.Errorf("get subscription market: %w", err)
	}
	return market, nil
}

func (r *Repository) ListAlerts(ctx context.Context, telegramUserID, subscriptionID int64, limit int, offset int64) ([]domainsubscriptions.Alert, string, error) {
	detail, err := r.getDetail(ctx, telegramUserID, subscriptionID, &limit, offset)
	return detail.Alerts, detail.QuoteAsset, err
}

func (r *Repository) getDetail(ctx context.Context, telegramUserID, subscriptionID int64, alertLimit *int, alertOffset int64) (domainsubscriptions.Detail, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT `+subscriptionColumns+`, m.exchange_id, m.external_id, m.updated_at,
		       CASE WHEN $3::bigint IS NULL THEN (
		           SELECT COUNT(DISTINCT sub.user_id)
		           FROM market_mind.subscriptions AS sub
		           JOIN market_mind.markets AS market ON market.id = sub.market_id
		           WHERE market.base_asset = m.base_asset AND market.quote_asset = m.quote_asset
		       ) ELSE 0 END AS subscriber_count,
		       a.id, a.type, a.value::text, a.direction, a.reference_price::text,
		       (CASE a.type
		           WHEN $5 THEN a.value
		           WHEN $6 THEN trim_scale(a.reference_price * (1 + a.value * 0.01))
		       END)::text AS target_price,
		       a.is_active
		`+subscriptionJoins+`
		LEFT JOIN LATERAL (
		    SELECT id, type, value, direction, reference_price, is_active
		    FROM market_mind.alerts
		    WHERE subscription_id = s.id
		    ORDER BY id
		    LIMIT $3 OFFSET $4
		) AS a ON TRUE
		WHERE u.telegram_user_id = $1 AND s.id = $2
		ORDER BY a.id
	`, telegramUserID, subscriptionID, alertLimit, alertOffset, alerts.Price, alerts.Percent)
	if err != nil {
		return domainsubscriptions.Detail{}, fmt.Errorf("query subscription detail: %w", err)
	}
	defer rows.Close()

	var detail domainsubscriptions.Detail
	found := false
	for rows.Next() {
		var alertID *int64
		var alertType *alerts.Kind
		var direction *alerts.Direction
		var value, referencePrice, targetPrice *string
		var isActive *bool
		if err := rows.Scan(&detail.ID, &detail.BaseAsset, &detail.QuoteAsset,
			&detail.ExchangeName, &detail.Price, &detail.ExchangeID, &detail.ExternalID, &detail.UpdatedAt, &detail.SubscriberCount,
			&alertID, &alertType, &value, &direction, &referencePrice, &targetPrice, &isActive); err != nil {
			return domainsubscriptions.Detail{}, fmt.Errorf("scan subscription detail: %w", err)
		}
		found = true
		if alertID != nil {
			if targetPrice == nil {
				return domainsubscriptions.Detail{}, fmt.Errorf("unknown type %q for alert %d", *alertType, *alertID)
			}
			detail.Alerts = append(detail.Alerts, domainsubscriptions.Alert{
				ID:             *alertID,
				Type:           *alertType,
				Value:          *value,
				Direction:      *direction,
				ReferencePrice: *referencePrice,
				TargetPrice:    *targetPrice,
				IsActive:       *isActive,
			})
		}
	}
	if err := rows.Err(); err != nil {
		return domainsubscriptions.Detail{}, fmt.Errorf("read subscription detail: %w", err)
	}
	if !found {
		return domainsubscriptions.Detail{}, domainsubscriptions.ErrNotFound
	}
	return detail, nil
}

func (r *Repository) Delete(ctx context.Context, telegramUserID, subscriptionID int64) error {
	tag, err := r.pool.Exec(ctx, `
		DELETE FROM market_mind.subscriptions AS s
		USING market_mind.users AS u
		WHERE s.user_id = u.id AND u.telegram_user_id = $1 AND s.id = $2
	`, telegramUserID, subscriptionID)
	if err != nil {
		return fmt.Errorf("delete subscription: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domainsubscriptions.ErrNotFound
	}
	return nil
}

func (r *Repository) GetPopularCryptocurrencies(ctx context.Context) ([]domainsubscriptions.PopularCoins, error) {
	query := `
    SELECT m.base_asset,
           m.quote_asset,
           COUNT(DISTINCT s.user_id) AS subscriber_count
    FROM market_mind.subscriptions AS s
    JOIN market_mind.markets AS m ON m.id = s.market_id
    GROUP BY m.base_asset, m.quote_asset
    ORDER BY subscriber_count DESC, m.base_asset, m.quote_asset
    LIMIT 3
	`

	rows, err := r.pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("query popular coins: %w", err)
	}

	coins, err := pgx.CollectRows(rows, pgx.RowToStructByPos[domainsubscriptions.PopularCoins])
	if err != nil {
		return nil, fmt.Errorf("read popular coins: %w", err)
	}

	return coins, nil
}
