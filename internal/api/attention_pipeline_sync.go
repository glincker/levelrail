package api

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

type failedPipelineSyncLister interface {
	ListFailedPipelineSyncs(ctx context.Context) ([]store.PipelineSync, error)
}

// pipelineSyncAttentionItems names each app whose last pipeline file sync failed,
// so a broken file does not leave the old pipelines running unnoticed.
func (rt *Router) pipelineSyncAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: f66ced4db266
	if rt.pipelineSync == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	lister, ok := rt.pipelineSync.store.(failedPipelineSyncLister)
	if !ok {
		return nil
	}
	failed, err := lister.ListFailedPipelineSyncs(r.Context())
	if err != nil {
		rt.logger.Warn("api: attention feed: list failed pipeline syncs failed", slog.String("error", err.Error()))
		return nil
	}
	if len(failed) == 0 {
		return nil
	}
	canSee, err := rt.appVisibilityFilter(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: app visibility failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, s := range failed {
		if !canSee(s.AppName) {
			continue
		}
		items = append(items, feedItem(attention.Warning, attention.KindPipelineSyncFailing, s.AppName,
			"The last sync failed: "+safeNoticeError(s.LastError), map[string]string{"app": s.AppName}))
	}
	return items
}
