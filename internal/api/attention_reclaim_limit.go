package api

import (
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/attention"
)

// reclaimLimitAttentionItems names each visible app OOM killed since a reclaim lowered
// its limit, while that limit can still be reverted.
func (rt *Router) reclaimLimitAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 7a13e5c9b0d4
	limits := rt.squeezeLimitStore()
	lister, ok := rt.apps.(restartEventLister)
	if limits == nil || !ok || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	records, err := limits.ListSqueezeLimits(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list reclaim limits failed", slog.String("error", err.Error()))
		return nil
	}
	if len(records) == 0 {
		return nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: reclaim limit visibility failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, rec := range records {
		if !canSee(rec.AppName) {
			continue
		}
		svc, err := rt.apps.GetDesiredService(ctx, rec.AppName)
		if err != nil {
			continue
		}
		// Same rule as the reclaim report: a limit changed by hand cannot be reverted.
		current := advisorLimitsOf(*svc).MemoryBytes
		if current != rec.AppliedMemory && (current != 0 || rec.PreviousMemory != 0) {
			continue
		}
		events, err := lister.ListRestartEvents(ctx, rec.AppName, squeezeRestartScan)
		if err != nil {
			rt.logger.Warn("api: attention feed: read restart history failed", slog.String("name", rec.AppName), slog.String("error", err.Error()))
			continue
		}
		for _, e := range events {
			if !e.OOMKilled || !e.At.After(rec.AppliedAt) {
				continue
			}
			detail := "The app was OOM killed since its limit was lowered. Revert restores the limit it had before."
			items = append(items, feedItem(attention.Warning, attention.KindReclaimLimitOOM, rec.AppName, detail, map[string]string{"app": rec.AppName}))
			break
		}
	}
	return items
}
