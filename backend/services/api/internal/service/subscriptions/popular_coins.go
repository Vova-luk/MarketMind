package subscriptions

import (
	"context"
	"fmt"

	domain "marketmind/api/internal/domain/subscriptions"
)

func (s *Service) ListPopularCoins(ctx context.Context) ([]domain.PopularCoins, error) {
	coins, err := s.repository.GetPopularCryptocurrencies(ctx)
	if err != nil {
		return nil, fmt.Errorf("list popular coins: %w", err)
	}
	return coins, nil
}
