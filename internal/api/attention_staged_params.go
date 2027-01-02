package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

// stagedParamsAttentionItems names each visible database whose staged parameters were never applied.
// The item carries no parameter names or values.
func (rt *Router) stagedParamsAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	// ref: 84e1b2f6c3a9
	params, ok := rt.databases.(databaseParamsStore)
	if !ok || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	days := rt.runtimeSettings.Int(ctx, runtimesettings.KeyDBParamsStagedWarnDays)
	if days <= 0 {
		return nil
	}
	dbs, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list databases failed", slog.String("error", err.Error()))
		return nil
	}
	canSee, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: staged parameters visibility failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, d := range rt.withoutPendingDatabases(ctx, dbs) {
		if !canSee(d.Name) {
			continue
		}
		p, err := params.GetDatabaseEngineParams(ctx, d.Name)
		if err != nil {
			rt.logger.Warn("api: attention feed: read staged parameters failed", slog.String("name", d.Name), slog.String("error", err.Error()))
			continue
		}
		if p.Pending == nil {
			continue
		}
		staged, err := time.Parse(time.RFC3339, p.StagedAt)
		if err != nil {
			continue
		}
		age := int(now.Sub(staged).Hours() / 24)
		if age < days {
			continue
		}
		it := feedItem(attention.Info, attention.KindDBParamsStaged, d.Name,
			fmt.Sprintf("Parameter changes were staged %d days ago and never applied.", age),
			map[string]string{"database": d.Name, "at": p.StagedAt})
		it.Link = "/databases/" + d.Name + "/overview#parameters"
		items = append(items, it)
	}
	return items
}
