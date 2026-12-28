package api

import (
	"context"
	"log/slog"
	"strings"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/email"
	"github.com/glincker/levelrail/internal/store"
)

// notifySecretRequester emails and pushes the person who sent the link. A token requester has no mailbox
// or browser, so the alert inbox entry is all it gets. Values are never part of the message.
func (rt *Router) notifySecretRequester(ctx context.Context, s store.SecretRequest, title string) {
	// ref: ea30d748931d
	if s.OwnerType != "session" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, emailChangeSendWait)
	defer cancel()
	text := title + " for " + s.App + "."
	if base := rt.dashboardURL(); base != "" {
		text += " " + base + "/apps/" + s.App
	}
	if rt.auth != nil && rt.emailReady(ctx) {
		if user, err := rt.auth.GetUserByID(ctx, s.OwnerID); err != nil {
			rt.logger.Warn("api: secret request: load requester failed", slog.String("error", err.Error()))
		} else if strings.Contains(user.Email, "@") {
			if err := email.SendMessage(ctx, rt.emailSender, email.Message{To: user.Email, Subject: "Secrets received for " + s.App, Text: text}); err != nil {
				rt.logger.Warn("api: secret request: email requester failed", slog.String("error", err.Error()))
			}
		}
	}
	if rt.deviceNotifier != nil {
		pctx := alerting.WithPushAudience(ctx, alerting.PushAudience{UserID: s.OwnerID, AppName: s.App})
		// Fails when the requester has no registered browser, which is not worth a warning.
		if err := rt.deviceNotifier.SendNotice(pctx, alerting.NotificationChannel{Kind: alerting.NotifyWebpush}, text); err != nil {
			rt.logger.Debug("api: secret request: push requester failed", slog.String("error", err.Error()))
		}
	}
}
