package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

// previewStatusPhrases orders the states that need a person, worst first.
var previewStatusPhrases = []struct{ status, phrase string }{
	{store.PreviewStatusFailed, "failed to deploy"},
	{store.PreviewStatusAwaitingApproval, "waiting for approval"},
	{store.PreviewStatusLimitReached, "rejected by the preview limit"},
}

// previewAttentionItems raises one item per visible app with a failed or held preview.
// It never includes status reasons, which can carry build output.
func (rt *Router) previewAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: f2838276321e
	if rt.previewEnvironments == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: preview visibility failed", slog.String("error", err.Error()))
		return nil
	}
	all, err := rt.previewEnvironments.ListPreviewEnvironments(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list previews failed", slog.String("error", err.Error()))
		return nil
	}
	counts := map[string]map[string]int{}
	for _, p := range all {
		if !canSee(p.AppName) {
			continue
		}
		for _, s := range previewStatusPhrases {
			if p.Status != s.status {
				continue
			}
			if counts[p.AppName] == nil {
				counts[p.AppName] = map[string]int{}
			}
			counts[p.AppName][p.Status]++
		}
	}
	apps := make([]string, 0, len(counts))
	for app := range counts {
		apps = append(apps, app)
	}
	slices.Sort(apps)
	var items []attention.Item
	for _, app := range apps {
		var parts []string
		for _, s := range previewStatusPhrases {
			if n := counts[app][s.status]; n > 0 {
				parts = append(parts, fmt.Sprintf("%d %s", n, s.phrase))
			}
		}
		it := feedItem(attention.Warning, attention.KindPreviewStuck, app, "Pull request previews: "+strings.Join(parts, ", ")+".", map[string]string{"app": app})
		it.Title = "Previews of " + app + " need attention"
		it.Action = "Open the previews page to redeploy, approve or remove them."
		it.Link = "/apps/" + app + "/previews"
		it.Class = attention.ClassIncident
		items = append(items, it)
	}
	return items
}
