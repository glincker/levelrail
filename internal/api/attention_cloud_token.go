package api

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/connhub"
	"github.com/glincker/levelrail/internal/store"
)

// cloudTokenAttentionItems lists cloud drive targets the daily probe found signed out.
func (rt *Router) cloudTokenAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 2accdddbc61f
	lister, ok := any(rt.apps).(interface {
		ListConnectionMeta(ctx context.Context) (map[string]store.ConnectionMeta, error)
	})
	if !ok || rt.backupTargets == nil || !rt.isInstanceAdmin(r, abilities) {
		return nil
	}
	ctx := r.Context()
	meta, err := lister.ListConnectionMeta(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list connection health failed", slog.String("error", err.Error()))
		return nil
	}
	targets, err := rt.backupTargets.ListBackupTargets(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list backup targets failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, t := range targets {
		m := meta[store.ConnectionRefBackupTarget+t.ID]
		if backup.CloudProvider(t.Endpoint) == "" || m.Health != connhub.HealthNeedsReconnect {
			continue
		}
		items = append(items, feedItem(attention.Warning, attention.KindCloudDriveReconnect, t.Name, m.HealthDetail, nil))
	}
	return items
}
