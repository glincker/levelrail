package api

import (
	"context"
	"log/slog"
	"net/url"
	"strings"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/eventhook"
	"github.com/glincker/levelrail/internal/eventhook/eventtypes"
	"github.com/glincker/levelrail/internal/store"
)

type outcomeObservable interface {
	ObserveOutcomes(f func(context.Context, alerting.DeployOutcome))
}

// observeDeployOutcomes turns every finished deploy the notifier hears about into an event.
func (rt *Router) observeDeployOutcomes() {
	// ref: 33a1919d6603
	if o, ok := rt.deployNotifier.(outcomeObservable); ok {
		o.ObserveOutcomes(rt.emitDeployOutcome)
	}
}

// emitDeployOutcome sends ids and codes only: error text and logs can carry secrets.
func (rt *Router) emitDeployOutcome(ctx context.Context, ev alerting.DeployOutcome) {
	// Notices without an attempt (canary, scheduled, pipeline, watch messages) are not an outcome.
	if rt.eventWebhooks == nil || ev.AttemptID == "" {
		return
	}
	typ := eventtypes.DeployFailed
	switch {
	case ev.RolledBackTo != "":
		typ = eventtypes.DeployRolledBack
	case ev.Succeeded:
		typ = eventtypes.DeploySucceeded
	}
	data := map[string]any{"app": ev.AppName, "deploy_id": ev.AttemptID}
	if ev.Image != "" {
		data["image"] = ev.Image
	}
	if a, err := rt.deployAttempts.GetDeployAttempt(ctx, ev.AttemptID); err != nil {
		rt.logger.Warn("api: deploy outcome event: load attempt failed", slog.String("attempt_id", ev.AttemptID), slog.String("error", err.Error()))
	} else {
		data["image"], data["commit_sha"], data["source"] = a.Image, a.CommitSHA, a.Source
	}
	switch typ {
	case eventtypes.DeploySucceeded:
		data["status"] = store.DeployAttemptStatusSucceeded
	case eventtypes.DeployFailed:
		data["status"] = store.DeployAttemptStatusFailed
	case eventtypes.DeployRolledBack:
		data["status"] = "rolled_back"
		data["rolled_back_to"], data["reason"] = ev.RolledBackTo, ev.Reason
	}
	if typ != eventtypes.DeploySucceeded && rt.ingressSettings != nil {
		base, err := rt.effectiveDashboardURL(ctx)
		if err != nil {
			rt.logger.Warn("api: deploy outcome event: load dashboard url failed", slog.String("error", err.Error()))
		} else if base = strings.TrimRight(base, "/"); base != "" {
			data["dashboard_url"] = base + "/apps/" + url.PathEscape(ev.AppName) + "/deploys/" + url.PathEscape(ev.AttemptID) + "/logs"
		}
	}
	rt.eventWebhooks.Emit(eventhook.Event{Type: typ, Data: data})
}
