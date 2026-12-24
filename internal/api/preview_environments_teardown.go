package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// teardownPullRequestPreview deletes a closed pull request's preview
// app and its member service(s), then its preview_environments row.
// Idempotent: a PR with no known preview (already torn down, or one
// that was opened before previews were enabled) is reported as ignored,
// not an error, the same "closing a PR twice" tolerance a real webhook
// delivery retry needs.
func (rt *Router) teardownPullRequestPreview(ctx context.Context, appName string, prNumber int) (int, string) {
	preview, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(ctx, appName, prNumber)
	if errors.Is(err, store.ErrPreviewEnvironmentNotFound) {
		// An override set before the PR opened must not outlive a PR that never got a preview.
		if label := rt.clearPRPreviewEnv(ctx, appName, prNumber); label != "" {
			return http.StatusMultiStatus, fmt.Sprintf("preview cleanup partially failed: %s\n", label)
		}
		return http.StatusOK, fmt.Sprintf("ignored: no preview environment found for pr #%d\n", prNumber)
	}
	if err != nil {
		rt.logger.Error("api: pull request webhook: load preview for teardown failed", slog.String("error", err.Error()), slog.String("app_name", appName), slog.Int("pr_number", prNumber))
		return http.StatusInternalServerError, "internal error\n"
	}

	return rt.teardownPreviewRecordReason(ctx, *preview, "The pull request was closed or merged, so this preview was removed.")
}

// teardownPreviewRecord is teardownPullRequestPreview's and
// handleTeardownPreview's (preview_environments_handlers.go, the manual
// teardown action) shared implementation: delete every member service,
// then the app row, then the preview_environments row itself, in that
// order, so a crash or a failed step always leaves something concrete
// (the row, or the still-linked app) for the next attempt to find and
// retry rather than an orphan with no record at all.
func (rt *Router) teardownPreviewRecord(ctx context.Context, preview store.PreviewEnvironment) (int, string) {
	return rt.teardownPreviewRecordReason(ctx, preview, "This preview was removed.")
}

// teardownPreviewRecordReason is teardownPreviewRecord with the reason shown
// in the pull request's status comment once the preview is gone.
// It waits for a running deploy of the same preview, so the caller must not hold that preview's
// deploy lock or previewAdmitMu; a caller that does uses teardownIdlePreviewRecord.
func (rt *Router) teardownPreviewRecordReason(ctx context.Context, preview store.PreviewEnvironment, reason string) (int, string) {
	// The wait can outlive the request, and a half done teardown would leave the preview running.
	ctx = context.WithoutCancel(ctx)
	rt.previewClosing.Store(preview.ID, struct{}{})
	defer rt.previewClosing.Delete(preview.ID)
	defer rt.previewDeployLocks.lock(preview.PreviewAppID)()

	cur, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(ctx, preview.AppName, preview.PRNumber)
	if errors.Is(err, store.ErrPreviewEnvironmentNotFound) || (err == nil && cur.ID != preview.ID) {
		return http.StatusOK, fmt.Sprintf("preview %q was already torn down\n", preview.PreviewAppID)
	}
	if err != nil {
		rt.logger.Error("api: preview teardown: reload failed", slog.String("error", err.Error()), slog.String("preview_id", preview.ID))
		return http.StatusInternalServerError, "internal error\n"
	}
	return rt.teardownPreviewRecordLocked(ctx, *cur, reason)
}

// teardownIdlePreviewRecord is the teardown for automatic cleanup. It never waits: a preview that
// is deploying, or that changed since the caller read it, is kept and reported as a conflict.
func (rt *Router) teardownIdlePreviewRecord(ctx context.Context, preview store.PreviewEnvironment, reason string) (int, string) {
	unlock, ok := rt.previewDeployLocks.tryLock(preview.PreviewAppID)
	if !ok {
		return http.StatusConflict, "preview is deploying\n"
	}
	defer unlock()
	cur, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(ctx, preview.AppName, preview.PRNumber)
	if err != nil && !errors.Is(err, store.ErrPreviewEnvironmentNotFound) {
		rt.logger.Error("api: preview teardown: reload failed", slog.String("error", err.Error()), slog.String("preview_id", preview.ID))
		return http.StatusInternalServerError, "internal error\n"
	}
	if err != nil || cur.ID != preview.ID || cur.HeadSHA != preview.HeadSHA || cur.UpdatedAt != preview.UpdatedAt {
		return http.StatusConflict, "preview changed meanwhile\n"
	}
	return rt.teardownPreviewRecordLocked(ctx, *cur, reason)
}

// errPreviewSuperseded stops a deploy whose preview was closed or moved to another commit.
var errPreviewSuperseded = errors.New("the preview was closed or moved to another commit while it was building")

// previewStillCurrent reports errPreviewSuperseded unless p is still the row and commit to deploy.
func (rt *Router) previewStillCurrent(ctx context.Context, p store.PreviewEnvironment) error {
	if _, closing := rt.previewClosing.Load(p.ID); closing {
		return errPreviewSuperseded
	}
	cur, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(ctx, p.AppName, p.PRNumber)
	if err != nil && !errors.Is(err, store.ErrPreviewEnvironmentNotFound) {
		return fmt.Errorf("check the preview before deploy: %w", err)
	}
	if err != nil || cur.ID != p.ID || cur.HeadSHA != p.HeadSHA || cur.Status != store.PreviewStatusDeploying {
		return errPreviewSuperseded
	}
	return nil
}

// teardownPreviewRecordLocked does the work. The caller holds the preview's deploy lock.
func (rt *Router) teardownPreviewRecordLocked(ctx context.Context, preview store.PreviewEnvironment, reason string) (int, string) {
	failed := rt.removePreviewDNS(ctx, preview)
	failed = append(failed, rt.teardownPreviewApp(ctx, preview.PreviewAppID)...)
	failed = append(failed, rt.teardownPreviewStatic(ctx, preview.PreviewAppID)...)
	failed = append(failed, rt.teardownPreviewEphemeralDatabases(ctx, preview.ID)...)
	failed = append(failed, rt.teardownPreviewDatabaseIsolations(ctx, preview.ID)...)
	if label := rt.clearPRPreviewEnv(ctx, preview.AppName, preview.PRNumber); label != "" {
		failed = append(failed, label)
	}
	if len(failed) > 0 {
		preview.Status = store.PreviewStatusFailed
		preview.StatusReason = fmt.Sprintf("teardown left %d resource(s) undeleted: %s", len(failed), strings.Join(failed, ", "))
		if err := rt.previewEnvironments.UpdatePreviewEnvironment(ctx, preview); err != nil {
			rt.logger.Error("api: preview teardown: record failure failed", slog.String("error", err.Error()), slog.String("preview_id", preview.ID))
		}
		rt.logger.Error("api: preview teardown partially failed", slog.String("app_name", preview.AppName), slog.Int("pr_number", preview.PRNumber), slog.Any("failed_resources", failed))
		return http.StatusMultiStatus, fmt.Sprintf("preview teardown partially failed: %d resource(s) undeleted\n", len(failed))
	}

	if err := rt.previewEnvironments.DeletePreviewEnvironment(ctx, preview.ID); err != nil {
		rt.logger.Error("api: preview teardown: delete record failed", slog.String("error", err.Error()), slog.String("preview_id", preview.ID))
		return http.StatusInternalServerError, "internal error\n"
	}

	rt.dropPreviewBuildCache(ctx, preview.PreviewAppID)
	rt.notifyPreviewRemoved(ctx, preview, reason)

	rt.logger.Info("api: preview torn down", slog.String("app_name", preview.AppName), slog.Int("pr_number", preview.PRNumber))
	return http.StatusOK, fmt.Sprintf("preview %q torn down\n", preview.PreviewAppID)
}

// teardownPreviewApp deletes every DesiredService belonging to
// previewAppID and, once none remain, the store.App row itself,
// mirroring handleDeleteApp/deleteAppIfOrphaned's own two-step deletion
// exactly. Returns the names of any services that failed to delete;
// nil means teardown fully succeeded. A previewAppID with no matching
// store.App (already deleted, e.g. a retried teardown) is treated as
// already torn down, not a failure.
func (rt *Router) teardownPreviewApp(ctx context.Context, previewAppID string) []string {
	app, err := rt.appGroups.GetAppByName(ctx, previewAppID)
	if errors.Is(err, store.ErrAppNotFound) {
		return nil
	}
	if err != nil {
		rt.logger.Error("api: teardown preview app: load app failed", slog.String("error", err.Error()), slog.String("preview_app_id", previewAppID))
		return []string{previewAppID}
	}

	services, err := rt.appGroups.ListServicesByApp(ctx, app.ID)
	if err != nil {
		rt.logger.Error("api: teardown preview app: list services failed", slog.String("error", err.Error()), slog.String("preview_app_id", previewAppID))
		return []string{previewAppID}
	}

	var failed []string
	// Recorded before any delete so a retry still knows what to remove.
	var volumes []string
	for _, svc := range services {
		if rt.isLocalNode(svc.NodeID) {
			for _, v := range svc.Volumes {
				volumes = append(volumes, v.Name)
			}
		}
	}
	if err := rt.previewEnvironments.AddPreviewPendingVolumes(ctx, previewAppID, volumes); err != nil {
		rt.logger.Error("api: teardown preview app: record volumes failed", slog.String("error", err.Error()), slog.String("preview_app_id", previewAppID))
		return []string{previewAppID + ":volumes"}
	}
	// Only a compose preview generates secrets itself; the shared bucket goes first, while members still mark it.
	composePreview := slices.ContainsFunc(services, func(s store.DesiredService) bool { return s.Labels[spec.NoSharedEnvLabel] != "" })
	if composePreview {
		if err := rt.deletePreviewSecrets(ctx, previewAppID); err != nil {
			rt.logger.Error("api: teardown preview app: delete secrets failed", slog.String("error", err.Error()), slog.String("preview_app_id", previewAppID))
			return []string{previewAppID + ":secrets"}
		}
	}
	for _, svc := range services {
		if isPreviewMail(svc) {
			for _, d := range svc.Domains {
				failed = append(failed, rt.dropPreviewMailDomain(ctx, svc.Name, d)...)
			}
		}
		if composePreview {
			// The row stays on failure so a retry finds the name again.
			if err := rt.deletePreviewSecrets(ctx, svc.Name); err != nil {
				rt.logger.Error("api: teardown preview app: delete secrets failed", slog.String("error", err.Error()), slog.String("service", svc.Name))
				failed = append(failed, svc.Name+":secrets")
				continue
			}
		}
		if err := rt.apps.DeleteDesiredService(ctx, svc.Name); err != nil && !errors.Is(err, store.ErrServiceNotFound) {
			rt.logger.Error("api: teardown preview app: delete service failed", slog.String("error", err.Error()), slog.String("service", svc.Name))
			failed = append(failed, svc.Name)
			continue
		}
		rt.dropRotationPolicies(ctx, svc.Name)
		builtHere := composePreview && svc.LocalImageID() != ""
		if (len(svc.Volumes) == 0 && !builtHere) || !rt.isLocalNode(svc.NodeID) {
			rt.teardownServiceContainers(svc.Name, svc.NodeID)
			continue
		}
		// Containers must be gone before their volumes and built images can be removed.
		if err := rt.teardownServiceContainersSync(ctx, svc); err != nil {
			rt.logger.Error("api: teardown preview app: remove containers failed", slog.String("error", err.Error()), slog.String("service", svc.Name))
			failed = append(failed, svc.Name)
			continue
		}
	}
	if len(failed) > 0 {
		return failed
	}
	if composePreview {
		rt.removePreviewImages(ctx, previewAppID)
	}
	volumes, err = rt.previewEnvironments.ListPreviewPendingVolumes(ctx, previewAppID)
	if err != nil {
		rt.logger.Error("api: teardown preview app: list pending volumes failed", slog.String("error", err.Error()), slog.String("preview_app_id", previewAppID))
		return []string{previewAppID + ":volumes"}
	}
	if owned, err := rt.previewOwnedVolumes(ctx, volumes); err != nil {
		rt.logger.Error("api: teardown preview app: resolve volumes failed", slog.String("error", err.Error()), slog.String("preview_app_id", previewAppID))
		return []string{previewAppID + ":volumes"}
	} else if volFailed := rt.removeExistingVolumes(ctx, owned, false); len(volFailed) > 0 {
		return volFailed
	}
	if err := rt.previewEnvironments.ClearPreviewPendingVolumes(ctx, previewAppID); err != nil {
		rt.logger.Error("api: teardown preview app: clear pending volumes failed", slog.String("error", err.Error()), slog.String("preview_app_id", previewAppID))
		return []string{previewAppID + ":volumes"}
	}

	sites, err := rt.ownedStaticSites(ctx, app.ID)
	if err != nil {
		rt.logger.Error("api: teardown preview app: list static sites failed", slog.String("error", err.Error()), slog.String("preview_app_id", previewAppID))
		return []string{previewAppID + ":static"}
	}
	for _, name := range sites {
		failed = append(failed, rt.teardownPreviewStatic(ctx, name)...)
	}
	if len(failed) > 0 {
		return failed
	}

	if err := rt.appGroups.DeleteApp(ctx, app.ID); err != nil && !errors.Is(err, store.ErrAppNotFound) {
		rt.logger.Error("api: teardown preview app: delete app row failed", slog.String("error", err.Error()), slog.String("preview_app_id", previewAppID))
		return []string{previewAppID}
	}
	return nil
}
