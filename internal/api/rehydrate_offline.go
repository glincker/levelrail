package api

import (
	"context"
	"time"

	"github.com/glincker/levelrail/internal/rehydrate"
	"github.com/glincker/levelrail/internal/store"
)

// OfflineRehydratePlan lists what a restored database would pull back, without a running server.
func OfflineRehydratePlan(ctx context.Context, db *store.DB, cfg rehydrate.Config, now time.Time) (rehydrate.Report, error) {
	inv := rehydrateInventory{&Router{databases: db, apps: db, backupHistory: db}}
	// Stale backups still count here: the point is what has nothing to restore at all.
	return rehydrate.BuildPlan(ctx, inv, cfg, rehydrate.PlanOptions{AllowStale: true}, now)
}
