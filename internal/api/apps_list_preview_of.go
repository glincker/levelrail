package api

import (
	"context"
	"log/slog"

	"github.com/glincker/levelrail/internal/store"
)

// appPreviewOfResource names the app and pull request a preview row was deployed for.
type appPreviewOfResource struct {
	App      string `json:"app"`
	PRNumber int    `json:"pr_number"`
}

// previewParentIndex maps preview app names to their parent with one lookup; a failure only leaves rows unmarked.
func (rt *Router) previewParentIndex(ctx context.Context, snap *callerSnapshot) map[string]appPreviewOfResource {
	// ref: 1e23229aafae
	if rt.previewEnvironments == nil {
		return nil
	}
	envs, err := snapshotLoad(ctx, snap, "preview_environments", func() ([]store.PreviewEnvironment, error) {
		return rt.previewEnvironments.ListPreviewEnvironments(ctx)
	})
	if err != nil {
		rt.logger.Warn("api: list apps: preview lookup failed", slog.String("error", err.Error()))
		return nil
	}
	out := make(map[string]appPreviewOfResource, len(envs))
	for _, p := range envs {
		if p.PreviewAppID != "" {
			out[p.PreviewAppID] = appPreviewOfResource{App: p.AppName, PRNumber: p.PRNumber}
		}
	}
	return out
}

// previewOf is nil unless the caller can read the parent, so the field reveals no app they cannot see.
func previewOf(parents map[string]appPreviewOfResource, svc store.DesiredService, canRead func(string) bool) *appPreviewOfResource {
	p, ok := parents[svc.Name]
	if !ok {
		// A compose preview's services are grouped under the preview name.
		p, ok = parents[svc.AppID]
	}
	if !ok || !canRead(p.App) {
		return nil
	}
	return &p
}
