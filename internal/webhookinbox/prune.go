package webhookinbox

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
)

// pruneEvery is how often expired webhooks are removed.
const pruneEvery = time.Hour

// Pruner removes webhooks past their retention.
type Pruner interface {
	PruneWebhookInbox(ctx context.Context, deliveredBefore, pendingBefore time.Time) (int64, error)
}

// RunPruner applies the retention settings until ctx ends.
func RunPruner(ctx context.Context, p Pruner, settings *runtimesettings.Service, logger *slog.Logger) {
	// ref: d90cb94961b8
	tick := time.NewTicker(pruneEvery)
	defer tick.Stop()
	for {
		now := time.Now()
		if _, err := p.PruneWebhookInbox(ctx,
			now.Add(-settings.Duration(ctx, runtimesettings.KeyWebhookInboxDeliveredRetention)),
			now.Add(-settings.Duration(ctx, runtimesettings.KeyWebhookInboxPendingRetention))); err != nil && ctx.Err() == nil {
			logger.Warn("webhook inbox: prune failed", slog.String("error", err.Error()))
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
