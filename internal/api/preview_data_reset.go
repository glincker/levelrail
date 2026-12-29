package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const auditPreviewReset = "preview.data.reset"

type resetPreviewDataRequest struct {
	// Confirm must equal the preview app name.
	Confirm string `json:"confirm"`
}

// previewSeedRefusal says why a fresh seed would be refused, so reset never deletes data it cannot put back.
func (rt *Router) previewSeedRefusal(ctx context.Context, appName string, s store.PreviewAppSettings) string {
	// ref: b993979ed4ac
	if s.DatabaseStrategy != store.PreviewDatabaseStrategySeed {
		return ""
	}
	source := s.SeedDatabase
	if source == "" {
		app, err := rt.apps.GetDesiredService(ctx, appName)
		if err != nil || app.DatabaseAttachment == nil {
			return "the app has no database attached to seed from"
		}
		source = app.DatabaseAttachment.DatabaseName
	}
	if !rt.seedSourceAllowed(ctx, appName, source) {
		return seedRefusedMessage(source)
	}
	if s.SeedMaskProfile != "" {
		if p, err := rt.maskingPlanFor(ctx, source); err != nil || p == nil {
			return "database " + source + " has no masking rules, so it could not be seeded again"
		}
	}
	return ""
}

// handleResetPreviewData drops the preview's own databases, then redeploys so
// the strategy, seed and migration run again. The URL and env stay. It only
// ever touches databases recorded as created for this preview.
func (rt *Router) handleResetPreviewData(w http.ResponseWriter, r *http.Request) {
	ctx, name := r.Context(), r.PathValue("name")
	req, ok := decodeJSON[resetPreviewDataRequest](w, r, 1<<12)
	if !ok {
		return
	}
	p, ok := rt.loadPreviewForAction(w, r)
	if !ok {
		return
	}
	if req.Confirm != p.PreviewAppID {
		writeError(w, http.StatusBadRequest, "confirm must equal \""+p.PreviewAppID+"\"")
		return
	}
	if rt.builder == nil {
		writeError(w, http.StatusNotImplemented, "deploys are not configured on this control plane")
		return
	}
	if p.Status != store.PreviewStatusActive && p.Status != store.PreviewStatusFailed {
		writeError(w, http.StatusConflict, "only a deployed or failed preview can be reset")
		return
	}
	settings := rt.previewSettings(ctx, name)
	if p.IsFork && !isImagePreview(*p) && !settings.AllowForkPreviews {
		writeError(w, http.StatusConflict, "this fork preview needs approval before it can be rebuilt")
		return
	}
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if err != nil {
		rt.internalError(w, "api: reset preview data: load git source", err, slog.String("name", name))
		return
	}
	if len(gs.Services) == 0 && len(gs.Databases) == 0 && gs.ComposePath == "" {
		safe, _ := forkSafePreviewPolicy(p.IsFork, settings)
		if why := rt.previewSeedRefusal(ctx, name, safe); why != "" {
			writeError(w, http.StatusConflict, "nothing was reset: "+why)
			return
		}
	}
	run, status, msg := rt.redeployRunner(ctx, *p, *gs)
	if run == nil {
		writeError(w, status, msg)
		return
	}
	if status, msg := rt.dropPreviewData(ctx, p); status != 0 {
		writeError(w, status, msg)
		return
	}
	rt.previewDeploys.Add(1)
	go func() { //nolint:gosec // outlives the request: a build can take minutes, same as redeploy
		defer rt.previewDeploys.Done()
		run(context.WithoutCancel(ctx))
	}()
	rt.auditNamedChange(r, auditPreviewReset, previewActionPath(p), http.StatusAccepted)
	writeJSON(w, http.StatusAccepted, rt.toPreviewEnvironmentResource(ctx, *p, rt.previewTTLFor(settings), rt.previewMailReader(r)))
}

// dropPreviewData removes the preview's own databases under its deploy lock and marks it deploying.
func (rt *Router) dropPreviewData(ctx context.Context, p *store.PreviewEnvironment) (int, string) {
	unlock, ok := rt.previewDeployLocks.tryLock(p.PreviewAppID)
	if !ok {
		return http.StatusConflict, "this preview is busy deploying"
	}
	defer unlock()
	// A half done removal must not be cut off by the client going away.
	ctx = context.WithoutCancel(ctx)
	cur, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(ctx, p.AppName, p.PRNumber)
	if err != nil || cur.ID != p.ID || cur.Status != p.Status {
		return http.StatusConflict, "the preview changed, try again"
	}
	dbs, err := rt.previewEnvironments.ListPreviewEphemeralDatabasesByPreview(ctx, p.ID)
	if err != nil {
		rt.logger.Error("api: reset preview data: list databases failed", slog.String("error", err.Error()), slog.String("preview_id", p.ID))
		return http.StatusInternalServerError, "internal error"
	}
	if len(dbs) == 0 {
		return http.StatusConflict, "this preview has no database of its own to reset"
	}
	if failed := rt.teardownPreviewEphemeralDatabases(ctx, p.ID); len(failed) > 0 {
		return http.StatusInternalServerError, "these preview databases could not be removed: " + strings.Join(failed, ", ")
	}
	p.Status, p.StatusReason = store.PreviewStatusDeploying, ""
	p.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if err := rt.previewEnvironments.UpdatePreviewEnvironment(ctx, *p); err != nil {
		rt.logger.Error("api: reset preview data: mark deploying failed", slog.String("error", err.Error()), slog.String("preview_id", p.ID))
		return http.StatusInternalServerError, "internal error"
	}
	return 0, ""
}
