package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/monitor"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// pausedMonitorAttentionItems lists paused monitors with no result for longer than the setting.
func (rt *Router) pausedMonitorAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	// ref: adfa8c1e711b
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
	days := rt.scheduleSetting(ctx, runtimesettings.KeyPausedMonitorDays, 7)
	before := now.Add(-time.Duration(days) * 24 * time.Hour)
	var items []attention.Item
	for _, m := range monitors {
		if m.Enabled {
			continue
		}
		last := lastMonitorResult(ctx, svc, m)
		if last.After(before) {
			continue
		}
		since := last.UTC().Format(time.RFC3339)
		it := feedItem(attention.Info, attention.KindMonitorPaused, m.ID, "Paused, nothing has been checked since "+since+".",
			map[string]string{"monitor_id": m.ID, "name": m.Name, "since": since})
		it.Title = "Monitor " + m.Name + " is paused"
		items = append(items, it)
	}
	return items
}

// lastMonitorResult is the newest probe on record, else when the monitor was made.
func lastMonitorResult(ctx context.Context, svc MonitorService, m monitor.Monitor) time.Time {
	last := m.CreatedAt
	h, err := svc.Results(ctx, m.ID, 0, 0)
	if err != nil {
		return last
	}
	var newest int64
	for _, res := range h.Raw {
		newest = max(newest, res.At)
	}
	for _, roll := range h.Rollup {
		newest = max(newest, roll.Bucket)
	}
	if at := time.Unix(newest, 0); newest > 0 && at.After(last) {
		return at
	}
	return last
}
