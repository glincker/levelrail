package api

import (
	"context"
	"log/slog"
)

const bulkActionUpdateImage = "update-image"

// bulkUpdateImage checks one app's tag against its registry and, outside a dry
// run, deploys a newer image through the same gates as the single-app check.
func (rt *Router) bulkUpdateImage(ctx context.Context, name string, dryRun bool) (status, message string) {
	// ref: 6e6e43fabd22
	if rt.imageAutoUpdates == nil {
		return bulkStatusSkipped, "image checks are not configured on this control plane"
	}
	result, err := rt.checkImageUpdateRecorded(ctx, name, true, !dryRun)
	switch {
	case err != nil:
		rt.logger.Warn("api: bulk apps: image update failed", slog.String("name", name), slog.String("error", err.Error()))
		return bulkStatusError, "the image could not be checked or deployed"
	case result == imageUpdateAvailable:
		return bulkStatusWouldRun, "newer image available"
	case result == imageUpdateRedeployed:
		return bulkStatusOK, result
	}
	return bulkStatusSkipped, result
}
