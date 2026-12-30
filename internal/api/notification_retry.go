package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/alerting"
)

// The original payload is not stored, so a retry tells the channel what it missed.
const retryNoticeFormat = "A %s notification from %s did not reach this channel. Check the dashboard for what happened."

type notificationNoticeSender interface {
	SendSystemNotice(ctx context.Context, c alerting.NotificationChannel, text string) error
}

// handleRetryNotificationDelivery retries one failed notification delivery
// (POST /api/v1/notification-channels/{id}/deliveries/{delivery}/retry).
func (rt *Router) handleRetryNotificationDelivery(w http.ResponseWriter, r *http.Request) {
	// ref: 91b277aae466
	sender, canNotice := rt.notificationChannelTester.(notificationNoticeSender)
	if rt.notificationChannels == nil || rt.notificationDeliveries == nil || !canNotice {
		writeError(w, http.StatusNotImplemented, "notification retry is not configured on this control plane")
		return
	}

	id, deliveryID := r.PathValue("id"), r.PathValue("delivery")
	channel, err := rt.notificationChannels.GetNotificationChannel(r.Context(), id)
	if errors.Is(err, alerting.ErrNotificationChannelNotFound) {
		writeError(w, http.StatusNotFound, "notification channel not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: retry notification delivery: load channel failed", err, slog.String("id", id))
		return
	}

	recent, err := rt.notificationDeliveries.ListNotificationDeliveries(r.Context(), id, maxNotificationDeliveryLimit, nil)
	if err != nil {
		rt.internalError(w, "api: retry notification delivery: list failed", err, slog.String("id", id))
		return
	}
	var found *alerting.NotificationDelivery
	for i := range recent {
		if recent[i].ID == deliveryID {
			found = &recent[i]
			break
		}
	}
	if found == nil {
		writeError(w, http.StatusNotFound, "delivery not found")
		return
	}
	// A held alert was never sent, so there is nothing to retry.
	if found.Success || found.Trigger == "alert-held" {
		writeError(w, http.StatusConflict, "only a failed delivery can be retried")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), notificationChannelTestTimeout)
	defer cancel()
	var sendErr error
	if found.Trigger == "test" {
		sendErr = rt.notificationChannelTester.SendChannelTest(ctx, *channel)
	} else {
		sendErr = sender.SendSystemNotice(ctx, *channel, fmt.Sprintf(retryNoticeFormat, found.Trigger, found.CreatedAt))
	}
	rt.recordNotificationDelivery(r.Context(), id, found.Trigger, found.ID, sendErr)
	if sendErr != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("retry failed: %s", alerting.RedactDeliveryError(sendErr.Error())))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
