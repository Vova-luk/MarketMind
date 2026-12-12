package alerts

import (
	"net/http"
	"time"

	"marketmind/api/internal/utils/httpresponse"
	"marketmind/api/internal/utils/requestctx"
	"marketmind/api/internal/utils/requestparams"
)

type alertStatsResponse struct {
	AlertID         int64      `json:"alert_id"`
	SubscriptionID  int64      `json:"subscription_id"`
	Name            string     `json:"name"`
	TriggerCount    int64      `json:"trigger_count"`
	LastTriggeredAt *time.Time `json:"last_triggered_at"`
}

func (h *Handler) Stats(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	telegramUserID, ok := requestctx.TelegramUserID(ctx)
	if !ok {
		httpresponse.WriteError(w, http.StatusUnauthorized, "TELEGRAM_AUTH_INVALID", "Missing or invalid Telegram initData")
		return
	}

	page, ok := requestparams.ParsePage(r.URL.RawQuery)
	if !ok {
		httpresponse.WriteError(w, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid pagination parameters")
		return
	}
	stats, err := h.service.ListStats(ctx, telegramUserID, page.Size+1, page.Offset())
	if err != nil {
		h.logger.ErrorContext(ctx, "list alert statistics", "error", err)
		httpresponse.WriteError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Could not list alert statistics")
		return
	}

	count := min(len(stats), page.Size)
	items := make([]alertStatsResponse, 0, count)
	for _, alert := range stats[:count] {
		items = append(items, alertStatsResponse{
			AlertID:         alert.AlertID,
			SubscriptionID:  alert.SubscriptionID,
			Name:            alert.Name,
			TriggerCount:    alert.TriggerCount,
			LastTriggeredAt: alert.LastTriggeredAt,
		})
	}
	httpresponse.WriteJSON(w, http.StatusOK, struct {
		Items    []alertStatsResponse `json:"items"`
		NextPage *int                 `json:"next_page"`
	}{Items: items, NextPage: page.NextPage(len(stats))})
}
