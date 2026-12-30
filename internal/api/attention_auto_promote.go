package api

import (
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/attention"
)

// autoPromoteAttentionItems lists enabled auto promotes whose last result is a failure,
// for callers who may read the source app. The reason describes the target of that run,
// so it needs read on that app; a failure against an earlier target is dropped.
func (rt *Router) autoPromoteAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 31e4540d49e4
	st, ok := rt.apps.(autoPromoteStore)
	if !ok || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	enabled, err := st.ListEnabledAppAutoPromotes(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list auto promotes failed", slog.String("error", err.Error()))
		return nil
	}
	if len(enabled) == 0 {
		return nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: app visibility failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, a := range enabled {
		if a.LastResult != autoPromoteResultFailed || !canSee(a.AppName) {
			continue
		}
		if a.LastTarget != "" && a.LastTarget != a.TargetApp {
			continue
		}
		detail := "The last auto promote failed"
		if a.LastTarget != "" && canSee(a.LastTarget) {
			if reason := safeNoticeError(a.LastDetail); reason != "" {
				detail = reason
			}
		}
		items = append(items, feedItem("warning", attention.KindAutoPromoteFailed, a.AppName, detail,
			map[string]string{"app": a.AppName}))
	}
	return items
}
