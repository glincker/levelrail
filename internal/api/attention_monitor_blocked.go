package api

import (
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/monitor"
	"github.com/glincker/levelrail/kit/netguard"
)

// blockedMonitorAttentionItems names the DNS monitors the address guard is failing, with the opt-in.
func (rt *Router) blockedMonitorAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 5b81c079ed99
	svc := rt.monitorSvc()
	if svc == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	// Monitors belong to the instance, not to a project.
	if allowed, err := rt.mayOnInstanceResource(r, AbilityRead, monitorsResource(r)); err != nil || !allowed {
		return nil
	}
	ctx := r.Context()
	monitors, err := svc.List(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list monitors failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, m := range monitors {
		if !m.Enabled || m.Kind != monitor.KindDNS {
			continue
		}
		// Results are newest first, so one row is the last outcome.
		h, err := svc.Results(ctx, m.ID, 0, 1)
		if err != nil {
			rt.logger.Warn("api: attention feed: read monitor results failed", slog.String("error", err.Error()), slog.String("monitor_id", m.ID))
			continue
		}
		if len(h.Raw) == 0 || h.Raw[0].Reason != monitor.ReasonBlocked {
			continue
		}
		detail := m.Spec.Host + " resolves only to addresses the control plane refuses. If it is meant to be private, set " +
			netguard.AllowPrivateEnv + "=true on the control plane and restart it."
		it := feedItem(attention.Warning, attention.KindMonitorBlocked, m.ID, detail,
			map[string]string{"monitor_id": m.ID, "name": m.Name})
		it.Title = "Monitor " + m.Name + " resolves only to private addresses"
		items = append(items, it)
	}
	return items
}
