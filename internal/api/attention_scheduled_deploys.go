package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

// attentionAppNames lists the apps the caller may see, canaries left out.
func (rt *Router) attentionAppNames(r *http.Request) []string {
	// ref: 28ab75ae4579
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: app visibility failed", slog.String("error", err.Error()))
		return nil
	}
	apps, err := listAppHeads(r.Context(), rt.apps, store.AppListFilter{})
	if err != nil {
		rt.logger.Warn("api: attention feed: list apps failed", slog.String("error", err.Error()))
		return nil
	}
	var names []string
	for _, svc := range apps {
		if !store.IsCanaryService(svc.Name) && canSee(svc.Name) {
			names = append(names, svc.Name)
		}
	}
	return names
}

// scheduledDeployAttentionItems raises one item per app whose newest scheduled
// deploy that came due did not ship, until a later run or deploy succeeds.
func (rt *Router) scheduledDeployAttentionItems(r *http.Request, abilities []string) []attention.Item {
	if rt.scheduledDeploys == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	// Pending, running and canceled rows never ran, so they clear nothing.
	rows, err := rt.scheduledDeploys.ListScheduledDeploys(ctx, "", []string{
		store.ScheduledDeployFired, store.ScheduledDeployPendingApproval,
		store.ScheduledDeploySkippedFreeze, store.ScheduledDeployMissed, store.ScheduledDeployFailed,
	}, 0)
	if err != nil {
		rt.logger.Warn("api: attention feed: list scheduled deploys failed", slog.String("error", err.Error()))
		return nil
	}
	newest := map[string]store.ScheduledDeploy{}
	for _, d := range rows {
		if cur, ok := newest[d.ServiceName]; !ok || d.RunAt.After(cur.RunAt) {
			newest[d.ServiceName] = d
		}
	}
	if len(newest) == 0 {
		return nil
	}
	var items []attention.Item
	for _, name := range rt.attentionAppNames(r) {
		d, ok := newest[name]
		if !ok {
			continue
		}
		var outcome string
		switch d.Status {
		case store.ScheduledDeployMissed:
			outcome = "was missed"
		case store.ScheduledDeployFailed:
			outcome = "failed"
		case store.ScheduledDeploySkippedFreeze:
			outcome = "was skipped by a deploy freeze"
		default:
			continue
		}
		if rt.deployedSince(ctx, name, d.RunAt) {
			continue
		}
		detail := "Due " + d.RunAt.UTC().Format(time.RFC3339) + "."
		if d.Reason != "" {
			detail += " " + secretmask.Mask(strings.TrimSpace(d.Reason))
		}
		it := feedItem(attention.Warning, attention.KindScheduledDeployMissed, name, detail, map[string]string{
			"app": name, "status": d.Status, "scheduled_deploy_id": d.ID,
		})
		it.Title = "Scheduled deploy of " + name + " " + outcome
		it.Action = "Open the app's deploys and retry it or schedule it again."
		it.Link = "/apps/" + url.PathEscape(name) + "/deploys"
		it.Class = attention.ClassIncident
		items = append(items, it)
	}
	return items
}

// deployedSince reports whether a deploy of name started after at and succeeded.
func (rt *Router) deployedSince(ctx context.Context, name string, at time.Time) bool {
	a := rt.newestSucceededAttempt(ctx, name)
	return a != nil && a.StartedAt.After(at)
}

// newestSucceededAttempt is name's running release, nil when it has none.
func (rt *Router) newestSucceededAttempt(ctx context.Context, name string) *store.DeployAttempt {
	p, ok := rt.deployAttempts.(deployAttemptPager)
	if !ok {
		return nil
	}
	id, err := p.NewestSucceededDeployAttemptID(ctx, name)
	if err != nil || id == "" {
		if err != nil {
			rt.logger.Warn("api: attention feed: newest deploy failed", slog.String("error", err.Error()), slog.String("name", name))
		}
		return nil
	}
	a, err := rt.deployAttempts.GetDeployAttempt(ctx, id)
	if err != nil {
		rt.logger.Warn("api: attention feed: load deploy failed", slog.String("error", err.Error()), slog.String("name", name))
		return nil
	}
	return a
}
