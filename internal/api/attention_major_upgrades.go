package api

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

type latestMajorUpgradeLister interface {
	ListLatestMajorUpgrades(ctx context.Context) ([]store.MajorUpgrade, error)
}

// majorUpgradeAttentionItems lists databases whose newest major upgrade or rollback did not complete.
// The stored error holds driver output and stays on the Upgrades tab.
func (rt *Router) majorUpgradeAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 4d15d96b7047
	lister, ok := rt.majorUpgrades.(latestMajorUpgradeLister)
	if !ok || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	ctx := r.Context()
	latest, err := lister.ListLatestMajorUpgrades(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list major upgrades failed", slog.String("error", err.Error()))
		return nil
	}
	if len(latest) == 0 {
		return nil
	}
	dbs, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list databases failed", slog.String("error", err.Error()))
		return nil
	}
	exists := make(map[string]bool, len(dbs))
	for _, d := range rt.withoutPendingDatabases(ctx, dbs) {
		exists[d.Name] = true
	}
	canSee, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: database visibility failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, u := range latest {
		if !exists[u.DatabaseName] || !canSee(u.DatabaseName) {
			continue
		}
		if it, ok := majorUpgradeItem(u); ok {
			items = append(items, it)
		}
	}
	return items
}

// majorUpgradeItem reads the outcome from status and error: a refused rollback keeps the old status,
// and an unsettled failure stays "running" with its reason set.
func majorUpgradeItem(u store.MajorUpgrade) (attention.Item, bool) {
	severity, state := attention.Warning, ""
	switch {
	case u.Status == store.BackupStatusFailed:
		state = "failed"
	case u.Status == store.BackupStatusSucceeded && u.Error != "":
		state = "rollback_refused"
	case u.Status == store.BackupStatusRunning && u.Error != "":
		severity, state = attention.Critical, "stopped"
	default:
		return attention.Item{}, false
	}
	detail := map[string]string{
		"failed":           "The major upgrade did not complete.",
		"rollback_refused": "The rollback was refused and nothing was changed.",
		"stopped":          "The upgrade or rollback is unfinished and the database may be stopped.",
	}[state]
	it := feedItem(severity, attention.KindMajorUpgradeFailed, u.DatabaseName, detail,
		map[string]string{"state": state, "from": u.FromVersion, "to": u.ToVersion})
	it.Title = "Major upgrade of " + u.DatabaseName + " needs attention"
	it.Action = "Open the database's Upgrades tab and read the reason."
	it.Link = upgradesLink(u.DatabaseName)
	return it, true
}
