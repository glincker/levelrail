package api

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/loadbalancer"
)

// lbBackendAttentionItems names the down backends of each visible load balanced app.
// Backends an operator disabled or drained are not down.
func (rt *Router) lbBackendAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 5780cb191696
	if rt.lb.store == nil || rt.lb.registry == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	rows, err := rt.lb.store.ListLoadBalancerRows(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list load balancers failed", slog.String("error", err.Error()))
		return nil
	}
	if len(rows) == 0 {
		return nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: load balancer visibility failed", slog.String("error", err.Error()))
		return nil
	}
	stats := rt.lbStats(ctx)
	var items []attention.Item
	for _, row := range rows {
		app := row.Service
		if !canSee(app) {
			continue
		}
		var cfg loadbalancer.Config
		if err := json.Unmarshal([]byte(row.Config), &cfg); err != nil {
			rt.logger.Warn("api: attention feed: decode load balancer failed", slog.String("name", app), slog.String("error", err.Error()))
			continue
		}
		obs, observed, err := rt.lbObservation(ctx, app, &cfg)
		if err != nil {
			rt.logger.Warn("api: attention feed: load balancer admin states failed", slog.String("name", app), slog.String("error", err.Error()))
		}
		if !observed || err != nil {
			continue
		}
		st := loadbalancer.BuildStatus(ctx, obs, stats, rt.lb.prober)
		var down []string
		for _, u := range st.Upstreams {
			if u.State == loadbalancer.StateUnhealthy {
				down = append(down, fmt.Sprintf("%s (%s): %s", u.ID, u.Dial, u.Reason))
			}
		}
		if len(down) == 0 {
			continue
		}
		detail := fmt.Sprintf("%d of %d backends down: %s.", len(down), len(st.Upstreams), strings.Join(down, "; "))
		it := feedItem(attention.Warning, attention.KindLBBackendDown, app, detail, map[string]string{"app": app})
		it.Link = "/apps/" + app + "/loadbalancer"
		items = append(items, it)
	}
	return items
}
