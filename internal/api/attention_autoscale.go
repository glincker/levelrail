package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/autoscale"
)

const (
	envAttentionAutoscaleStuck     = "APP_ATTENTION_AUTOSCALE_STUCK_AFTER"
	defaultAttentionAutoscaleStuck = 15 * time.Minute
	autoscaleStuckScan             = 100
)

type autoscaleStuckReader interface {
	ListAutoscalePolicies(ctx context.Context) ([]autoscale.Policy, error)
	GetAutoscaleState(ctx context.Context, app string) (autoscale.State, bool, error)
	ListAutoscaleEvents(ctx context.Context, app string, limit int) ([]autoscale.Event, error)
	AutoscaleReplicas(ctx context.Context, app string) (int, bool, error)
}

// autoscaleAttentionItems raises one item per app whose autoscaler has been unable to act for too long.
func (rt *Router) autoscaleAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	// ref: ae7d426bccda
	reader, ok := rt.apps.(autoscaleStuckReader)
	if !ok || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	policies, err := reader.ListAutoscalePolicies(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list autoscale policies failed", slog.String("error", err.Error()))
		return nil
	}
	if len(policies) == 0 {
		return nil
	}
	visible := map[string]bool{}
	for _, name := range rt.attentionAppNames(r) {
		visible[name] = true
	}
	after := envDuration(envAttentionAutoscaleStuck, defaultAttentionAutoscaleStuck)
	var items []attention.Item
	for _, p := range policies {
		if !visible[p.App] {
			continue
		}
		st, found, err := reader.GetAutoscaleState(ctx, p.App)
		if err != nil {
			rt.logger.Warn("api: attention feed: get autoscale state failed", slog.String("error", err.Error()), slog.String("name", p.App))
			continue
		}
		if !found || !autoscaleStuckReason(st.Reason) {
			continue
		}
		if _, suspended, err := reader.AutoscaleReplicas(ctx, p.App); err != nil || suspended {
			continue
		}
		events, err := reader.ListAutoscaleEvents(ctx, p.App, autoscaleStuckScan)
		if err != nil {
			rt.logger.Warn("api: attention feed: list autoscale events failed", slog.String("error", err.Error()), slog.String("name", p.App))
			continue
		}
		since := autoscaleStuckSince(events, st.Reason)
		if since.IsZero() || now.Sub(since) < after {
			continue
		}
		detail := "Stuck since " + since.UTC().Format(time.RFC3339) + " (" + st.Reason + "): " + safeNoticeError(st.Message)
		it := feedItem(attention.Warning, attention.KindAutoscaleStuck, p.App, detail, map[string]string{"app": p.App, "reason": st.Reason})
		it.Title = "Autoscaling of " + p.App + " is stuck"
		it.Action = autoscaleStuckAction(st.Reason)
		it.Link = "/apps/" + url.PathEscape(p.App) + "/resources"
		it.Class = attention.ClassIncident
		items = append(items, it)
	}
	return items
}

func autoscaleStuckReason(reason string) bool {
	return reason == autoscale.ReasonMetricsUnavailable || reason == autoscale.ReasonNoCapacity || reason == autoscale.ReasonScaleFailed
}

func autoscaleStuckAction(reason string) string {
	switch reason {
	case autoscale.ReasonNoCapacity:
		return "Free capacity or add a server, or lower the replica maximum."
	case autoscale.ReasonScaleFailed:
		return "Open the app's autoscaling, read the error and fix why the replica count cannot be written."
	}
	return "Check that the app is running and reporting metrics, or choose another autoscaling metric."
}

// autoscaleStuckSince dates the streak from history (newest first). A failing write alternates
// scale and failed events, so those scale events belong to the streak.
func autoscaleStuckSince(events []autoscale.Event, reason string) time.Time {
	if len(events) == 0 {
		return time.Time{}
	}
	since := events[0].At
	for i := 1; i < len(events); i++ {
		e := events[i]
		retry := reason == autoscale.ReasonScaleFailed && events[i-1].Kind == autoscale.EventFailed &&
			(e.Kind == autoscale.EventScaledUp || e.Kind == autoscale.EventScaledDown)
		if e.Reason != reason && !retry {
			break
		}
		since = e.At
	}
	return since
}
