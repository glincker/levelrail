package alerting

import (
	"context"
	"log/slog"
	"slices"
	"strings"
)

// FollowerSource names the accounts following an app.
type FollowerSource interface {
	AppFollowerIDs(ctx context.Context, app string) ([]string, error)
}

// WithFollowers pushes deploy outcomes to the accounts that follow the app.
func (d *DeployDispatcher) WithFollowers(f FollowerSource) *DeployDispatcher {
	// ref: 1389bcba2eeb
	d.followers = f
	return d
}

// notifyFollowers is best effort. An app with its own browser push target already reaches them.
func (d *DeployDispatcher) notifyFollowers(ctx context.Context, ev DeployOutcome, targets []DeployTarget) {
	if d.followers == nil || d.pushSender == nil || ev.AppName == "" {
		return
	}
	if slices.ContainsFunc(targets, func(t DeployTarget) bool { return t.Enabled && t.NotifyKind == NotifyWebpush }) {
		return
	}
	ids, err := d.followers.AppFollowerIDs(ctx, ev.AppName)
	if err != nil {
		d.logger.Warn("alerting: list app followers failed", slog.String("app_name", ev.AppName), slog.String("error", err.Error()))
		return
	}
	title, body := followMessage(ev)
	ctx = WithPushLink(ctx, deployPushLink(DeployTarget{}, ev))
	for _, id := range ids {
		if err := d.pushSender.Send(ctx, title, body, PushAudience{AppName: ev.AppName, UserID: id}); err != nil {
			d.logger.Warn("alerting: follower push failed", slog.String("app_name", ev.AppName), slog.String("error", RedactDeliveryError(err.Error())))
		}
	}
}

func followMessage(ev DeployOutcome) (title, body string) {
	switch {
	case ev.RolledBackTo != "":
		return "Rolled back: " + ev.AppName, strings.TrimSpace("The last release was rolled back automatically. " + ev.Reason)
	case ev.Succeeded:
		return "Deploy succeeded: " + ev.AppName, deployPushBody(ev)
	default:
		return "Deploy FAILED: " + ev.AppName, deployPushBody(ev)
	}
}
