package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// webhookSilentAttentionItems names each visible app whose git webhook never delivered
// within the grace period. It carries the setup values and never the signing secret.
func (rt *Router) webhookSilentAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	// ref: 290699a8c247
	if rt.gitSources == nil || rt.webhookDeliveries == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	hours := rt.runtimeSettings.Int(ctx, runtimesettings.KeyGitWebhookSilentGraceHours)
	if hours <= 0 {
		return nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: silent webhook visibility failed", slog.String("error", err.Error()))
		return nil
	}
	sources, err := rt.gitSources.ListGitSources(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list git sources failed", slog.String("error", err.Error()))
		return nil
	}
	cutoff := now.Add(-time.Duration(hours) * time.Hour)
	var items []attention.Item
	for _, s := range sources {
		app := s.ServiceName
		if !canSee(app) || !rt.webhookNeverDelivered(ctx, app, cutoff) {
			continue
		}
		hook := rt.gitSourceWebhookStatus(ctx, app)
		where := "URL " + hook.URL
		if hook.Source == webhookSourceRelative {
			where = "URL is this control plane's public address followed by " + hook.URL + " (no public URL is set, so set one first)"
		}
		detail := "No webhook delivery has arrived since this repository was connected, so pushes do not deploy by webhook. Add it on the git provider: " + where + ", content type application/json, events push and pull_request, with the source's webhook secret."
		if rt.gitPollConfig(ctx).Enabled {
			detail += " Polling may still pick up new commits."
		}
		it := feedItem(attention.Warning, attention.KindWebhookSilent, app, detail, map[string]string{
			"app": app, "url": hook.URL, "content_type": "application/json", "events": "push,pull_request",
		})
		it.Link = "/apps/" + app + "/source"
		items = append(items, it)
	}
	return items
}

// webhookNeverDelivered is false on any lookup error, so a failed read never accuses a working source.
func (rt *Router) webhookNeverDelivered(ctx context.Context, app string, cutoff time.Time) bool {
	gs, err := rt.gitSources.GetGitSource(ctx, app)
	if err != nil {
		rt.logger.Warn("api: attention feed: load git source failed", slog.String("name", app), slog.String("error", err.Error()))
		return false
	}
	since := gs.CreatedAt
	var rel store.GitSourceReliability
	if rt.gitRel != nil {
		if rel, err = rt.gitRel.GetGitSourceReliability(ctx, app); err != nil {
			rt.logger.Warn("api: attention feed: load git source reliability failed", slog.String("name", app), slog.String("error", err.Error()))
			return false
		}
	}
	if !rel.LastWebhookAt.IsZero() {
		return false
	}
	if rel.WebhookChangedAt.After(since) {
		since = rel.WebhookChangedAt
	}
	if since.IsZero() || since.After(cutoff) {
		return false
	}
	if rel.WebhookState == "" && rt.coveredByGitHubApp(ctx, gs) {
		return false
	}
	ds, err := rt.webhookDeliveries.ListWebhookDeliveries(ctx, app, 1, nil)
	if err != nil {
		rt.logger.Warn("api: attention feed: list webhook deliveries failed", slog.String("name", app), slog.String("error", err.Error()))
		return false
	}
	return len(ds) == 0
}

// coveredByGitHubApp is true when the connected GitHub App delivers events without a per repository hook.
func (rt *Router) coveredByGitHubApp(ctx context.Context, gs *store.GitSource) bool {
	if !gs.AppAuth || rt.githubApp == nil {
		return false
	}
	conn, err := rt.githubApp.GetGitHubAppConnection(ctx)
	if err != nil || conn.InstallationID == nil {
		return false
	}
	instance := conn.InstanceURL
	if instance == "" {
		instance = "https://github.com"
	}
	host, _ := repoHostAndPath(gs.RepoURL)
	return host != "" && strings.EqualFold(host, repoURLHost(instance))
}
