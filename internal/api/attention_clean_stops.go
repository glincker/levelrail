package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/cleanstop"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// cleanStopAttentionItems raises one item per visible app that keeps being killed when it is stopped.
func (rt *Router) cleanStopAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: e583fd13cc61
	if rt.runtimeSettings == nil || rt.appEvents() == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: app visibility failed", slog.String("error", err.Error()))
		return nil
	}
	apps, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list apps failed", slog.String("error", err.Error()))
		return nil
	}
	threshold := rt.stopSettingInt(ctx, runtimesettings.KeyCleanStopAttentionForced)
	var names []string
	for _, svc := range apps {
		if !store.IsCanaryService(svc.Name) && canSee(svc.Name) && rt.stopsMeasured(svc) {
			names = append(names, svc.Name)
		}
	}
	events, err := rt.appEvents().ListRecentAppEvents(ctx, names, store.AppEventContainerStop, rt.stopSettingInt(ctx, runtimesettings.KeyCleanStopWindow))
	if err != nil {
		rt.logger.Warn("api: attention feed: read stops failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, name := range names {
		s := cleanstop.Summarize(cleanstop.FromEvents(events[name]))
		if s.State != cleanstop.StateForced || s.Forced < threshold {
			continue
		}
		it := feedItem(attention.Warning, attention.KindForcedStop, name,
			fmt.Sprintf("killed on %d of its last %d stops", s.Forced, s.Stops),
			map[string]string{"app": name, "forced": strconv.Itoa(s.Forced), "stops": strconv.Itoa(s.Stops)})
		it.Link = "/apps/" + name + "/services"
		items = append(items, it)
	}
	return items
}
