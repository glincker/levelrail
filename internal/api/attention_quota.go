package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/quota"
	"github.com/glincker/levelrail/internal/store"
)

// quotaAttentionItems raises one item per team, project or environment dimension
// at or above the warning percentage. Only scopes with an explicit row or the
// default team are swept, so an unlimited instance costs two queries.
func (rt *Router) quotaAttentionItems(r *http.Request, abilities []string) []attention.Item {
	db := rt.quotaDB()
	if db == nil || !rt.isInstanceAdmin(r, abilities) {
		return nil
	}
	ctx := r.Context()
	scopes := map[string][]string{quota.ScopeTeam: {store.DefaultTeamID}}
	for _, scope := range []string{quota.ScopeTeam, quota.ScopeProject, quota.ScopeEnvironment} {
		ids, err := db.QuotaScopeIDs(ctx, scope)
		if err != nil {
			rt.logger.Warn("api: attention feed: list quota scopes failed", slog.String("error", err.Error()))
			return nil
		}
		scopes[scope] = append(scopes[scope], ids...)
	}
	warn := quotaWarnPercent()
	var items []attention.Item
	seen := map[string]bool{}
	for scope, ids := range scopes {
		for _, id := range ids {
			if seen[scope+id] {
				continue
			}
			seen[scope+id] = true
			limits, err := rt.effectiveQuota(ctx, db, scope, id)
			if err != nil || limits.Unlimited() {
				continue
			}
			used, err := db.QuotaUsage(ctx, scope, id)
			if err != nil {
				continue
			}
			name := rt.quotaScopeName(ctx, scope, id)
			for _, res := range quota.Resources {
				pct := quota.Percent(used.Get(res), limits.Get(res))
				if pct < warn {
					continue
				}
				severity := attention.Warning
				if pct >= 100 {
					severity = attention.Critical
				}
				detail := fmt.Sprintf("%s of %s used", formatQuotaAmount(res, used.Get(res)), formatQuotaAmount(res, limits.Get(res)))
				it := feedItem(severity, attention.KindQuotaNearLimit, scope+"/"+id+"/"+res, detail,
					map[string]string{"scope": scope, "scope_id": id, "name": name, "resource": res, "percent": fmt.Sprint(pct)})
				it.Title = fmt.Sprintf("%s %q is at %d%% of its %s quota", scope, name, pct, res)
				it.Link = rt.quotaLink(ctx, scope, id)
				items = append(items, it)
			}
		}
	}
	return items
}

func (rt *Router) quotaLink(ctx context.Context, scope, id string) string {
	if scope == quota.ScopeProject {
		return "/projects/" + id
	}
	if scope == quota.ScopeEnvironment && rt.environments != nil {
		if e, err := rt.environments.GetEnvironment(ctx, id); err == nil {
			return "/projects/" + e.ProjectID + "/environments/" + id
		}
		return "/projects"
	}
	return "/settings/teams"
}
