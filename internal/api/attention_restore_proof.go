package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"time"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

const (
	kindRestoreUnproven = "backup_restore_unproven"
	linkAppsRestore     = "/apps"
)

// restoreProofAttentionItems recommends a restore drill for apps whose data is
// backed up but has no recent passed drill. Apps with no backup at all are the
// backup coverage item's job, so they are left out here.
func (rt *Router) restoreProofAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 791f8b55ef73
	if rt.backupProtection == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	rows, err := rt.backupHealth(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: restore proof health failed", slog.String("error", err.Error()))
		return nil
	}
	canSeeApp, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: app visibility failed", slog.String("error", err.Error()))
		return nil
	}
	services, err := listAppHeads(ctx, rt.apps, store.AppListFilter{})
	if err != nil {
		rt.logger.Warn("api: attention feed: list apps failed", slog.String("error", err.Error()))
		return nil
	}
	interval := time.Duration(rt.globalDrillHours(ctx)) * time.Hour
	local := rt.localBackupTargetIDs(ctx)
	now := time.Now()
	var names []string
	for _, svc := range services {
		if store.IsCanaryService(svc.Name) || !canSeeApp(svc.Name) {
			continue
		}
		for _, res := range appRestoreProofFromRows(rows, local, svc, now, interval) {
			if res.LatestBackupID != "" && res.State != proofProven && res.State != proofLocalOnly {
				names = append(names, svc.Name)
				break
			}
		}
	}
	if len(names) == 0 {
		return nil
	}
	sort.Strings(names)
	detail := fmt.Sprintf("%d apps have backups but no recent passed restore drill: %s", len(names), joinFirst(names, 5))
	it := feedItem(attention.Info, kindRestoreUnproven, "apps", detail, map[string]string{"count": fmt.Sprint(len(names))})
	it.Title = fmt.Sprintf("%d apps have unproven restores", len(names))
	it.Action = "Press Run restore tests on Status, or open the app and press Run drill"
	it.Link, it.Class = linkAppsRestore, attention.ClassRecommendation
	if len(names) == 1 {
		it.Detail = names[0] + " has backups but no recent passed restore drill"
		it.Title = fmt.Sprintf("Restore of %s is unproven", names[0])
		it.Link = linkAppsRestore + "/" + url.PathEscape(names[0])
	}
	return []attention.Item{it}
}
