package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

const (
	auditPreviewRedeploy = "preview.redeploy"
	auditPreviewStop     = "preview.stop"
	auditPreviewWake     = "preview.wake"
)

const previewBeingRemoved = "this preview is being removed: tear it down again to retry what is left"

type redeployPreviewRequest struct {
	// SHA, when set, must equal the head commit this preview last recorded.
	SHA string `json:"sha,omitempty"`
}

// loadPreviewForAction resolves {name} and {number} to a preview row and writes the 400 or 404 itself.
func (rt *Router) loadPreviewForAction(w http.ResponseWriter, r *http.Request) (*store.PreviewEnvironment, bool) {
	// ref: a46d7f31ba8f
	name := r.PathValue("name")
	prNumber, err := strconv.Atoi(r.PathValue("number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "pr number must be an integer")
		return nil, false
	}
	preview, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(r.Context(), name, prNumber)
	if errors.Is(err, store.ErrPreviewEnvironmentNotFound) {
		writeError(w, http.StatusNotFound, "no preview environment found for this pull request")
		return nil, false
	}
	if err != nil {
		rt.internalError(w, "api: preview action: load failed", err, slog.String("name", name), slog.Int("pr_number", prNumber))
		return nil, false
	}
	return preview, true
}

func previewActionPath(p *store.PreviewEnvironment) string {
	return "/api/v1/apps/" + p.AppName + "/previews/" + strconv.Itoa(p.PRNumber)
}

// handleRedeployPreviewEnvironment rebuilds one preview at its recorded head commit (or recorded image) through the normal deploy path.
func (rt *Router) handleRedeployPreviewEnvironment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	name := r.PathValue("name")
	var req redeployPreviewRequest
	if r.ContentLength != 0 {
		var ok bool
		if req, ok = decodeJSON[redeployPreviewRequest](w, r, 1<<12); !ok {
			return
		}
	}
	preview, ok := rt.loadPreviewForAction(w, r)
	if !ok {
		return
	}
	if rt.builder == nil {
		writeError(w, http.StatusNotImplemented, "deploys are not configured on this control plane")
		return
	}
	if preview.Status == store.PreviewStatusAwaitingApproval {
		writeError(w, http.StatusConflict, "this fork preview is waiting for approval: approve it instead")
		return
	}
	if preview.Status == store.PreviewStatusDeploying {
		writeError(w, http.StatusConflict, "this preview is already deploying")
		return
	}
	if previewRemovalPending(*preview) {
		writeError(w, http.StatusConflict, previewBeingRemoved)
		return
	}
	if sha := strings.TrimSpace(req.SHA); sha != "" && !strings.EqualFold(sha, preview.HeadSHA) {
		writeError(w, http.StatusConflict, "sha does not match this preview's latest known head commit")
		return
	}
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		writeError(w, http.StatusNotFound, "no git source connected for this app")
		return
	}
	if err != nil {
		rt.internalError(w, "api: redeploy preview: load git source", err, slog.String("name", name))
		return
	}
	if preview.IsFork && !isImagePreview(*preview) && !rt.previewSettings(ctx, name).AllowForkPreviews {
		writeError(w, http.StatusConflict, "this fork preview needs approval before it can be rebuilt")
		return
	}

	run, status, msg := rt.redeployRunner(ctx, *preview, *gs)
	if run == nil {
		writeError(w, status, msg)
		return
	}
	// Recorded now so a waiting client never reads the old active row as the finished rebuild.
	preview.Status, preview.StatusReason = store.PreviewStatusDeploying, ""
	preview.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if err := rt.previewEnvironments.UpdatePreviewEnvironment(ctx, *preview); err != nil {
		rt.internalError(w, "api: redeploy preview: mark deploying", err, slog.String("name", name))
		return
	}
	rt.previewDeploys.Add(1)
	go func() { //nolint:gosec // outlives the request: a build can take minutes, same as the webhook path
		defer rt.previewDeploys.Done()
		run(context.WithoutCancel(ctx))
	}()
	rt.auditNamedChange(r, auditPreviewRedeploy, previewActionPath(preview), http.StatusAccepted)

	writeJSON(w, http.StatusAccepted, rt.toPreviewEnvironmentResource(ctx, *preview, rt.previewTTLFor(rt.previewSettings(ctx, name)), rt.previewMailReader(r)))
}

// redeployRunner returns the deploy to run for one preview, or a refusal. An image preview reuses
// the image its service runs now; a git preview reuses its recorded head commit.
func (rt *Router) redeployRunner(ctx context.Context, p store.PreviewEnvironment, gs store.GitSource) (func(context.Context), int, string) {
	if isImagePreview(p) {
		req := createPreviewRequest{PRNumber: p.PRNumber, Branch: p.Branch, SHA: p.HeadSHA}
		if isGroupedPreviewSource(gs) {
			req.Images = rt.recordedPreviewImages(ctx, p.PreviewAppID, gs)
		} else if svc, err := rt.apps.GetDesiredService(ctx, p.PreviewAppID); err == nil {
			req.Image = svc.Image
		}
		if req.Image == "" && len(req.Images) == 0 {
			return nil, http.StatusConflict, "the image this preview ran is no longer recorded: create it again"
		}
		return func(dctx context.Context) {
			_, status, msg := rt.deployPreviewFromImage(context.WithValue(dctx, previewNoEvictKey{}, true), p.AppName, gs, req)
			if status >= http.StatusBadRequest {
				rt.logger.Warn("api: redeploy preview from image failed", slog.String("app_name", p.AppName), slog.Int("pr_number", p.PRNumber), slog.String("reason", strings.TrimSpace(msg)))
			}
		}, 0, ""
	}

	baseRef := gs.Branch
	if baseRef == "" {
		baseRef = webhook.DefaultBranch
	}
	head, base := p.HeadRepo, p.HeadRepo
	if p.IsFork || head == "" {
		// An empty base reads as a fork to the deploy path, which is the safe default.
		base = ""
	}
	ev := webhook.PullRequestEvent{
		Action: webhook.PullRequestSynchronize, Number: p.PRNumber, HeadRef: p.Branch, HeadSHA: p.HeadSHA,
		BaseRef: baseRef, HeadRepoFullName: head, BaseRepoFullName: base,
	}
	return func(dctx context.Context) {
		rt.deployPreviewEnvironment(dctx, p.AppName, gs, ev, p.IsFork)
	}, 0, ""
}

// recordedPreviewImages are the images the services of a grouped preview run now, by service key.
// Services with a fixed image in app.yaml are left out, so a redeploy follows that file.
func (rt *Router) recordedPreviewImages(ctx context.Context, previewAppID string, gs store.GitSource) map[string]string {
	members, err := rt.composeMembers(ctx, previewAppID)
	if err != nil {
		return nil
	}
	images := map[string]string{}
	for _, m := range withoutPreviewMail(members) {
		key, ok := strings.CutPrefix(m.Name, previewAppID+"-")
		if !ok || m.Image == "" {
			continue
		}
		if svc, known := gs.Services[key]; len(gs.Services) > 0 && (!known || svc.Build.Type == spec.BuildImage) {
			continue
		}
		images[key] = m.Image
	}
	return images
}

// previewServiceNames lists the service names that make up one preview.
func (rt *Router) previewServiceNames(ctx context.Context, previewAppID string) ([]string, error) {
	app, err := rt.appGroups.GetAppByName(ctx, previewAppID)
	if errors.Is(err, store.ErrAppNotFound) {
		return []string{previewAppID}, nil
	}
	if err != nil {
		return nil, err
	}
	svcs, err := rt.appGroups.ListServicesByApp(ctx, app.ID)
	if err != nil {
		return nil, err
	}
	if len(svcs) == 0 {
		return []string{previewAppID}, nil
	}
	names := make([]string, 0, len(svcs))
	for _, svc := range svcs {
		names = append(names, svc.Name)
	}
	return names, nil
}

// previewStopped reports whether every service of the preview is suspended. A lookup failure reads as running.
func (rt *Router) previewStopped(ctx context.Context, p store.PreviewEnvironment) bool {
	services, err := rt.previewServices(ctx, p.PreviewAppID)
	return err == nil && allSuspended(services)
}

func allSuspended(services []store.DesiredService) bool {
	return len(services) > 0 && !slices.ContainsFunc(services, func(s store.DesiredService) bool { return !s.Suspended })
}

// previewServices loads the services that make up one preview, none for a static or unbuilt one.
func (rt *Router) previewServices(ctx context.Context, previewAppID string) ([]store.DesiredService, error) {
	names, err := rt.previewServiceNames(ctx, previewAppID)
	if err != nil {
		return nil, err
	}
	out := make([]store.DesiredService, 0, len(names))
	for _, n := range names {
		svc, err := rt.apps.GetDesiredService(ctx, n)
		if errors.Is(err, store.ErrServiceNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("load service %q: %w", n, err)
		}
		out = append(out, *svc)
	}
	return out, nil
}

// handleStopPreviewEnvironment suspends every service of one preview and keeps its row and TTL.
func (rt *Router) handleStopPreviewEnvironment(w http.ResponseWriter, r *http.Request) {
	rt.setPreviewSuspended(w, r, true, auditPreviewStop)
}

// handleWakePreviewEnvironment starts the services of a stopped preview again.
func (rt *Router) handleWakePreviewEnvironment(w http.ResponseWriter, r *http.Request) {
	rt.setPreviewSuspended(w, r, false, auditPreviewWake)
}

// setPreviewSuspended stops or starts every service of a preview without touching its row, so the TTL clock keeps running.
func (rt *Router) setPreviewSuspended(w http.ResponseWriter, r *http.Request, stop bool, action string) {
	ctx := r.Context()
	preview, ok := rt.loadPreviewForAction(w, r)
	if !ok {
		return
	}
	resp := func() {
		out := rt.toPreviewEnvironmentResource(ctx, *preview, rt.previewTTLFor(rt.previewSettings(ctx, preview.AppName)), rt.previewMailReader(r))
		writeJSON(w, http.StatusOK, out)
	}
	if previewRemovalPending(*preview) {
		writeError(w, http.StatusConflict, previewBeingRemoved)
		return
	}
	if preview.Status != store.PreviewStatusActive && preview.Status != store.PreviewStatusFailed {
		writeError(w, http.StatusConflict, fmt.Sprintf("a preview that is %s cannot be stopped or woken", preview.Status))
		return
	}
	if rt.previewStopped(ctx, *preview) == stop {
		resp()
		return
	}
	names, err := rt.previewServiceNames(ctx, preview.PreviewAppID)
	if err != nil {
		rt.internalError(w, "api: preview "+action+": list services", err, slog.String("preview_app", preview.PreviewAppID))
		return
	}
	if !stop && preview.IsFork {
		held, err := rt.unsecuredForkServices(ctx, *preview)
		if err != nil {
			rt.internalError(w, "api: preview "+action+": check fork services", err, slog.String("preview_app", preview.PreviewAppID))
			return
		}
		if len(held) > 0 {
			writeError(w, http.StatusConflict, "this fork preview was stopped by an upgrade: redeploy it or push a commit to start it again")
			return
		}
	}
	if !stop {
		// All of them first, so that a held one does not leave the preview half started.
		for _, n := range names {
			if hold, err := rt.volumeWorkHold(ctx, n); err != nil {
				rt.internalError(w, "api: preview "+action+": look for volume work", err, slog.String("service", n))
				return
			} else if hold != "" {
				writeError(w, http.StatusConflict, n+": "+hold)
				return
			}
		}
	}
	for _, n := range names {
		if err := rt.apps.UpdateServiceSuspended(ctx, n, stop); errors.Is(err, store.ErrStartHeldByVolumeWork) {
			writeError(w, http.StatusConflict, n+": "+msgVolumeWorkBegan)
			return
		} else if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
			rt.internalError(w, "api: preview "+action+": update service", err, slog.String("service", n))
			return
		}
		if stop {
			if err := rt.endSleepOnHandStop(ctx, n); err != nil {
				rt.logger.Warn("api: preview stop: clear sleep failed", slog.String("error", err.Error()), slog.String("service", n))
			}
		}
	}
	rt.auditNamedChange(r, action, previewActionPath(preview), http.StatusOK)
	resp()
}
