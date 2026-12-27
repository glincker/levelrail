package api

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/attention"
)

const kindIaCExportDrift = "iac_export_drift"

// iacExportDriftAttentionItems names each visible app whose exported file and live
// settings disagreed at the last check. Text carries no repository content or values.
func (rt *Router) iacExportDriftAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: d99ac91756ec
	ts := rt.iacTargets()
	if ts == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	targets, err := ts.ListIaCExportTargets(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list iac export targets failed", slog.String("error", err.Error()))
		return nil
	}
	if len(targets) == 0 {
		return nil
	}
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list apps failed", slog.String("error", err.Error()))
		return nil
	}
	exists := map[string]bool{}
	for _, s := range services {
		exists[s.Name] = true
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: iac export visibility failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, t := range targets {
		if !iacDrifted(t.State) || !exists[t.App] || !canSee(t.App) {
			continue
		}
		detail := "The live settings differ from the file exported to Git."
		if t.State == "missing" {
			detail = "The file exported to Git is no longer in the repository."
		}
		if !t.CheckedAt.IsZero() {
			detail += " Last checked " + t.CheckedAt.UTC().Format(time.RFC3339) + "."
		}
		it := feedItem(attention.Warning, kindIaCExportDrift, t.App, detail, map[string]string{"app": t.App, "state": t.State})
		it.Title = "Git and live settings of " + t.App + " disagree"
		it.Action = "Open the app, compare it with the exported file, then export again or apply the file."
		it.Link = "/apps/" + t.App
		it.Class = attention.ClassIncident
		items = append(items, it)
	}
	return items
}
