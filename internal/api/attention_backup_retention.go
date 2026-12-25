package api

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// retentionNoticeRows bounds the audit rows read per feed build.
const retentionNoticeRows = 500

// retentionRemovedAttentionItems lists the newest large backup cleanup of each database and volume the caller
// may read, from the audit entries the scheduler wrote in the last days.
func (rt *Router) retentionRemovedAttentionItems(r *http.Request, abilities []string, now time.Time) []attention.Item {
	// ref: b7e18372b594
	if rt.auditLog == nil || rt.runtimeSettings == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	days := rt.runtimeSettings.Int(ctx, runtimesettings.KeyBackupRetentionNoticeDays)
	rows, err := rt.auditLog.ListAuditEntries(ctx, retentionNoticeRows, nil, store.AuditEntryFilter{
		Action: backup.AuditActionRetentionRemoved, Since: now.AddDate(0, 0, -days),
	})
	if err != nil {
		rt.logger.Warn("api: attention feed: list retention notices failed", slog.String("error", err.Error()))
		return nil
	}
	if len(rows) == 0 {
		return nil
	}
	canSeeDB, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: database visibility failed", slog.String("error", err.Error()))
		return nil
	}
	canSeeApp, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: app visibility failed", slog.String("error", err.Error()))
		return nil
	}
	seen := map[string]bool{}
	var items []attention.Item
	for _, row := range rows {
		var n backup.PruneNotice
		if err := json.Unmarshal([]byte(row.Detail), &n); err != nil || (n.Database == "" && n.App == "") || seen[row.Path] {
			continue
		}
		seen[row.Path] = true
		if (n.Database != "" && !canSeeDB(n.Database)) || (n.App != "" && !canSeeApp(n.App)) {
			continue
		}
		items = append(items, retentionRemovedItem(row.ID, n))
	}
	return items
}

func retentionRemovedItem(id string, n backup.PruneNotice) attention.Item {
	params := map[string]string{"count": strconv.Itoa(n.Count), "before": n.Before}
	for key, v := range map[string]int{"keep": n.Keep, "daily": n.Daily, "weekly": n.Weekly, "monthly": n.Monthly} {
		if v > 0 {
			params[key] = strconv.Itoa(v)
		}
	}
	link := "/databases/" + url.PathEscape(n.Database)
	if n.Database == "" {
		params["app"], params["volume"] = n.App, n.Volume
		link = "/apps/" + url.PathEscape(n.App) + "/volumes"
	}
	it := feedItem(attention.Info, attention.KindBackupRetentionRemoved, n.Resource(), "Rule: "+n.Rule(), params)
	it.Title = fmt.Sprintf("Retention removed %d old backups of %s", n.Count, n.Resource())
	// One id per cleanup, so silencing it does not hide a later one.
	it.ID = attention.KindBackupRetentionRemoved + ":" + id
	it.Link = link
	return it
}
