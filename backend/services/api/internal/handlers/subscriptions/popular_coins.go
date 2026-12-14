package subscriptions

import (
	"net/http"

	"marketmind/api/internal/utils/httpresponse"
)

func (h *Handler) PopularCoins(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	coins, err := h.service.ListPopularCoins(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "list popular coins", "error", err)
		httpresponse.WriteError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Could not list popular coins")
		return
	}

	items := make([]popularCoinResponse, 0, len(coins))
	for _, coin := range coins {
		items = append(items, popularCoinResponse{
			BaseAsset:       coin.BaseAsset,
			QuoteAsset:      coin.QuoteAsset,
			SubscriberCount: coin.Count,
		})
	}
	httpresponse.WriteJSON(w, http.StatusOK, struct {
		Items []popularCoinResponse `json:"items"`
	}{Items: items})
}
