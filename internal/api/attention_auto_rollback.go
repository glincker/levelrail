package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

// Restarts and stops after a rollback sit above it in history, so a few rows are read.
const autoRollbackLookback = 10

type rolledBackAttemptLister interface {
	ListRolledBackDeployAttempts(ctx context.Context, per int) (map[string][]store.DeployAttempt, error)
}

// autoRollbackAttentionItems raises one item per app rolled back automatically,
// until any later deploy.
func (rt *Router) autoRollbackAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 30390083a640
	p, ok := rt.deployAttempts.(rolledBackAttemptLister)
	if !ok || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	byApp, err := p.ListRolledBackDeployAttempts(r.Context(), autoRollbackLookback)
	if err != nil {
		rt.logger.Warn("api: attention feed: list deploys failed", slog.String("error", err.Error()))
		return nil
	}
	if len(byApp) == 0 {
		return nil
	}
	var items []attention.Item
	for _, name := range rt.attentionAppNames(r) {
		back, bad, found := standingRollback(byApp[name])
		if !found {
			continue
		}
		from, to := releaseLabel(bad), releaseLabel(back)
		detail := "Rolled back after a crash loop. The newer release is not running."
		it := feedItem(attention.Warning, attention.KindAutoRollback, name, detail, map[string]string{
			"app": name, "deploy_id": bad.ID, "rollback_id": back.ID, "from": from, "to": to,
		})
		it.Title = name + " was rolled back automatically from " + from + " to " + to
		it.Action = "Open the failed deploy, fix the cause and ship again."
		it.Link = "/apps/" + url.PathEscape(name) + "/deploys/" + url.PathEscape(bad.ID) + "/logs"
		it.Class = attention.ClassIncident
		items = append(items, it)
	}
	return items
}

// standingRollback returns the succeeded automatic rollback that is still the
// newest release change, and the deploy it replaced. rows are newest first.
func standingRollback(rows []store.DeployAttempt) (back, bad store.DeployAttempt, found bool) {
	for i, a := range rows {
		switch a.Source {
		case store.DeployAttemptSourceRestart, store.DeployAttemptSourceStart, store.DeployAttemptSourceStop:
			continue
		case store.DeployAttemptSourceAutoRollback:
		default:
			return back, bad, false
		}
		if a.Status != store.DeployAttemptStatusSucceeded {
			return back, bad, false
		}
		for _, old := range rows[i+1:] {
			if old.Image != a.Image && old.Source != store.DeployAttemptSourceRestart {
				return a, old, true
			}
		}
		return back, bad, false
	}
	return back, bad, false
}

// releaseLabel is the short commit of a release, or its image without one.
func releaseLabel(a store.DeployAttempt) string {
	if len(a.CommitSHA) > 7 {
		return a.CommitSHA[:7]
	}
	if a.CommitSHA != "" {
		return a.CommitSHA
	}
	return a.Image
}
