package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// logBudgetAttentionItems warns for each visible app whose stored logs reach the
// configured share of its budget, before the sweep starts trimming.
func (rt *Router) logBudgetAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 08cc93810a8a
	if rt.logBudgets == nil || rt.runtimeSettings == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: app visibility failed", slog.String("error", err.Error()))
		return nil
	}
	entries, err := rt.logUsage(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: read log usage failed", slog.String("error", err.Error()))
		return nil
	}
	warn := float64(rt.runtimeSettings.Int(r.Context(), runtimesettings.KeyLogBudgetWarnPct))
	var items []attention.Item
	for _, u := range entries {
		app, ok := strings.CutPrefix(u.ResourceID, logBudgetResourcePrefix)
		if !ok || u.BudgetBytes <= 0 || !canSee(app) {
			continue
		}
		pct := float64(u.Bytes) / float64(u.BudgetBytes) * 100
		if pct < warn {
			continue
		}
		detail := fmt.Sprintf("%.0f%% of the %d MiB log budget is used", pct, u.BudgetBytes>>20)
		items = append(items, feedItem(attention.Warning, attention.KindLogBudgetNear, app, detail, map[string]string{"percent": fmt.Sprintf("%.0f", pct)}))
	}
	return items
}
