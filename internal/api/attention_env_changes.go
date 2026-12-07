package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/lognorm"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// envChangeFeedRows bounds the history read per feed build.
const envChangeFeedRows = 1000

// envChangeAttentionItems lists recent env edits, one item per app. Key names and
// actors need read:sensitive; other callers see that something changed, nothing more.
func (rt *Router) envChangeAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	if rt.envProtect.changes == nil || rt.runtimeSettings == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	hours := rt.runtimeSettings.Int(ctx, runtimesettings.KeyEnvChangeFeedHours)
	if hours <= 0 {
		return nil
	}
	rows, err := rt.envProtect.changes.ListEnvChangesSince(ctx, now.Add(-time.Duration(hours)*time.Hour), envChangeFeedRows)
	if err != nil {
		rt.logger.Warn("api: attention feed: list env changes failed", slog.String("error", err.Error()))
		return nil
	}
	type appChange struct {
		keys   map[string]bool
		actors map[string]bool
	}
	byApp := map[string]*appChange{}
	for _, c := range rows {
		a := byApp[c.AppName]
		if a == nil {
			a = &appChange{keys: map[string]bool{}, actors: map[string]bool{}}
			byApp[c.AppName] = a
		}
		a.keys[c.Key] = true
		a.actors[lognorm.Scrub(c.Actor)] = true
	}
	protected := rt.protectedAppNames(r)
	sensitive := hasAbility(abilities, AbilityReadSensitive)
	names := make([]string, 0, len(byApp))
	for n := range byApp {
		names = append(names, n)
	}
	sort.Strings(names)
	items := make([]attention.Item, 0, len(names))
	for _, n := range names {
		a := byApp[n]
		detail := fmt.Sprintf("%d keys changed", len(a.keys))
		params := map[string]string{"app": n, "count": fmt.Sprint(len(a.keys))}
		if sensitive {
			keys, actors := sortedKeys(a.keys), sortedKeys(a.actors)
			detail = keysTitle("Changed", keys) + " by " + strings.Join(actors, ", ")
		}
		severity := attention.Info
		if protected[n] {
			severity = attention.Warning
		}
		it := feedItem(severity, attention.KindEnvChanged, n, detail, params)
		it.Link = "/apps/" + n + "/environment"
		items = append(items, it)
	}
	return items
}

// protectedAppNames maps app names that sit in a protected environment.
func (rt *Router) protectedAppNames(r *http.Request) map[string]bool {
	out := map[string]bool{}
	if rt.environments == nil {
		return out
	}
	svcs, err := rt.serviceLabelHeads(r.Context())
	if err != nil {
		return out
	}
	// One environment lookup per environment, not per app: the feed used to issue a query for every app.
	protected := map[string]bool{}
	for _, s := range svcs {
		p, seen := protected[s.EnvironmentID]
		if !seen {
			p = rt.environmentProtected(r.Context(), s.EnvironmentID)
			protected[s.EnvironmentID] = p
		}
		if p {
			out[s.Name] = true
		}
	}
	return out
}

// serviceLabelHeads lists every app with only name, environment and labels when the store can, so fleet-wide feed checks skip decoding full rows.
func (rt *Router) serviceLabelHeads(ctx context.Context) ([]store.DesiredService, error) {
	if hs, ok := rt.apps.(interface {
		ListServiceLabelHeads(context.Context) ([]store.DesiredService, error)
	}); ok {
		return hs.ListServiceLabelHeads(ctx)
	}
	return rt.apps.ListDesiredServices(ctx)
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
