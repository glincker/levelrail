package api

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

// markPRPreviewsRemoving marks a deleted app's pull request previews before any slow work, so a
// restart or a busy preview leaves them for the sweep. It returns the previews to tear down.
func (rt *Router) markPRPreviewsRemoving(ctx context.Context, appName string) []store.PreviewEnvironment {
	// ref: cc328803f3d5
	if rt.previewEnvironments == nil {
		return nil
	}
	ctx = context.WithoutCancel(ctx)
	rows, err := rt.previewEnvironments.ListPreviewEnvironmentsByApp(ctx, appName)
	if err != nil {
		rt.logger.Error("api: delete app: list previews failed", slog.String("error", err.Error()), slog.String("name", appName))
		return nil
	}
	for i := range rows {
		if err := rt.markPreviewRemoving(ctx, &rows[i]); err != nil {
			rt.logger.Error("api: delete app: mark preview removing failed", slog.String("error", err.Error()), slog.String("preview_id", rows[i].ID))
		}
	}
	return rows
}

// teardownRemovedPRPreviews must run outside the app name lock: it waits for a running preview deploy.
func (rt *Router) teardownRemovedPRPreviews(ctx context.Context, rows []store.PreviewEnvironment) {
	for _, p := range rows {
		if status, _ := rt.teardownPreviewRecord(ctx, p); status != http.StatusOK {
			rt.logger.Warn("api: delete app: preview removal pending", slog.String("name", p.AppName), slog.String("preview_app_id", p.PreviewAppID))
		}
	}
}
