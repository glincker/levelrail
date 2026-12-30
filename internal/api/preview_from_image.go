package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/diskguard"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/sourcecache"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

const maxImagePreviewPRNumber = 1 << 24

var (
	previewBranchPattern = lazyre.New(`^[A-Za-z0-9._/-]{0,200}$`)
	previewSHAPattern    = lazyre.New(`^[0-9a-fA-F]{0,64}$`)
)

// isImagePreview marks a preview made from a CI image: its head repo is the app name, which no
// "owner/name" webhook repo can equal.
func isImagePreview(p store.PreviewEnvironment) bool {
	return p.HeadRepo != "" && p.HeadRepo == p.AppName
}

// removeImagePreviewService undoes a deploy whose row vanished. An app group this run did not
// create is left alone and only the preview's own service goes.
func (rt *Router) removeImagePreviewService(ctx context.Context, previewName string, appExisted bool) []string {
	if !appExisted {
		return rt.teardownPreviewApp(ctx, previewName)
	}
	svc, err := rt.apps.GetDesiredService(ctx, previewName)
	if errors.Is(err, store.ErrServiceNotFound) {
		return nil
	}
	if err != nil {
		rt.logger.Error("api: create preview from image: load service failed", slog.String("error", err.Error()), slog.String("service", previewName))
		return []string{previewName}
	}
	if err := rt.apps.DeleteDesiredService(ctx, previewName); err != nil && !errors.Is(err, store.ErrServiceNotFound) {
		rt.logger.Error("api: create preview from image: remove service failed", slog.String("error", err.Error()), slog.String("service", previewName))
		return []string{previewName}
	}
	rt.teardownServiceContainers(previewName, svc.NodeID)
	return nil
}

type previewNoEvictKey struct{}

// previewNoEvict is true for an image preview, whose caller-chosen PR number must never evict a real preview.
func previewNoEvict(ctx context.Context) bool {
	v, _ := ctx.Value(previewNoEvictKey{}).(bool)
	return v
}

type createPreviewRequest struct {
	PRNumber int `json:"pr_number"`
	// Image is the image of an app that runs one service.
	Image string `json:"image,omitempty"`
	// Images are the images of a multi-service or compose app, by service key.
	Images map[string]string `json:"images,omitempty"`
	Branch string            `json:"branch,omitempty"`
	SHA    string            `json:"sha,omitempty"`
}

// handleCreatePreviewFromImage handles POST /api/v1/apps/{name}/previews: a
// preview of a CI-built image, with no source fetch or build on this host.
func (rt *Router) handleCreatePreviewFromImage(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ctx := r.Context()

	req, ok := decodeJSON[createPreviewRequest](w, r, 1<<16)
	if !ok {
		return
	}
	req.Image = strings.TrimSpace(req.Image)
	if req.PRNumber <= 0 || req.PRNumber > maxImagePreviewPRNumber {
		writeError(w, http.StatusBadRequest, "pr_number must be a positive integer")
		return
	}
	if !previewBranchPattern.MatchString(req.Branch) || !previewSHAPattern.MatchString(req.SHA) {
		writeError(w, http.StatusBadRequest, "branch or sha has invalid characters")
		return
	}
	if (req.Image == "") == (len(req.Images) == 0) {
		writeError(w, http.StatusBadRequest, "image is required for an app with one service, images with one image per service for the others; send one of them")
		return
	}
	if req.Image != "" {
		if err := validateImageReference(req.Image); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	for _, key := range slices.Sorted(maps.Keys(req.Images)) {
		req.Images[key] = strings.TrimSpace(req.Images[key])
		if err := validateImageReference(req.Images[key]); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("images[%q]: %s", key, err))
			return
		}
	}
	if rt.builder == nil {
		writeError(w, http.StatusNotImplemented, "deploys are not configured on this control plane")
		return
	}

	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		writeError(w, http.StatusNotFound, "no git source connected for this app")
		return
	}
	if err != nil {
		rt.internalError(w, "api: create preview from image: load git source failed", err, slog.String("name", name))
		return
	}
	if !gs.PreviewEnabled {
		writeError(w, http.StatusConflict, "preview environments are not enabled for this app")
		return
	}
	grouped := isGroupedPreviewSource(*gs)
	settings := rt.previewSettings(ctx, name)
	switch {
	case isStaticPreviewSource(*gs):
		writeError(w, http.StatusConflict, "a static site has no image to preview, send its folder as a folder preview instead")
		return
	case grouped && len(req.Images) == 0:
		writeError(w, http.StatusConflict, "this app has several services, send images with one image per service")
		return
	case !grouped && len(req.Images) > 0:
		writeError(w, http.StatusConflict, "this app has one service, send image instead of images")
		return
	case len(gs.Services) > 0:
		if _, err := imagePreviewServices(gs.Services, settings.ExcludeServices, req.Images); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	if len(gs.Databases) > 0 {
		writeError(w, http.StatusConflict, "image previews do not support apps with databases")
		return
	}
	// A grouped app never gets the app's database, so its strategy does not matter here.
	if !grouped && (settings.DatabaseStrategy == store.PreviewDatabaseStrategyFresh || settings.DatabaseStrategy == store.PreviewDatabaseStrategySeed) {
		writeError(w, http.StatusConflict, "image previews do not support the fresh or seed database strategy")
		return
	}

	// The same gates a plain image deploy of the parent runs, since the preview inherits its env.
	parents, err := rt.previewParents(ctx, name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusConflict, "deploy the app once before previewing its images")
		return
	}
	if err != nil {
		rt.internalError(w, "api: create preview from image: load app failed", err, slog.String("name", name))
		return
	}
	// Recorded against the preview's own name so a refusal does not land on the production app.
	candidates := imagePreviewCandidates(name, parents, req)
	guarded := parents[0]
	guarded.Name = previewAppName(name, req.PRNumber)
	if rt.refuseLowDisk(w, diskguard.OpPull) || rt.refuseNodeCritical(ctx, w, guarded, candidates[0].Image, store.DeployAttemptSourceImage) {
		return
	}
	for _, c := range candidates {
		if _, ok := rt.policyGate(w, r, c, policyOverride{}); !ok {
			return
		}
	}
	if !rt.previewParentGates(w, r, name, parents, hintImagePreviewProtected) {
		return
	}

	// Detached from the request so a client disconnect cannot strand a row in deploying.
	rt.previewDeploys.Add(1)
	defer rt.previewDeploys.Done()
	preview, status, msg := rt.deployPreviewFromImage(context.WithValue(context.WithoutCancel(ctx), previewNoEvictKey{}, true), name, *gs, req)
	if preview == nil {
		if status < http.StatusBadRequest {
			status = http.StatusConflict
		}
		writeError(w, status, strings.TrimSpace(msg))
		return
	}
	writeJSON(w, http.StatusCreated, rt.toPreviewEnvironmentResource(ctx, *preview, rt.previewTTLFor(settings), rt.previewMailReader(r)))
}

func (rt *Router) deployPreviewFromImage(ctx context.Context, appName string, gs store.GitSource, req createPreviewRequest) (*store.PreviewEnvironment, int, string) {
	// The caller holds the deploy ability and supplies the image, so it is not treated as a fork.
	ev := webhook.PullRequestEvent{Number: req.PRNumber, HeadRef: req.Branch, HeadSHA: req.SHA, HeadRepoFullName: appName, BaseRepoFullName: appName}
	previewName := previewAppName(appName, req.PRNumber)
	defer rt.previewDeployLocks.lock(previewName)()

	// Checked under the same lock the webhook path holds, so a fork hold cannot be erased in between.
	existing, err := rt.previewEnvironments.GetPreviewEnvironmentByAppAndPR(ctx, appName, req.PRNumber)
	if err != nil && !errors.Is(err, store.ErrPreviewEnvironmentNotFound) {
		rt.logger.Error("api: create preview from image: load preview failed", slog.String("error", err.Error()), slog.String("app_name", appName))
		return nil, http.StatusInternalServerError, "internal error"
	}
	if err == nil && (existing.IsFork || existing.Status == store.PreviewStatusAwaitingApproval) {
		return nil, http.StatusConflict, "this pull request preview is a fork awaiting approval"
	}
	if err == nil && !isImagePreview(*existing) {
		// Whatever its status, so a webhook row and its comment id are never taken over.
		return nil, http.StatusConflict, "a pull request preview from the git host already uses this number"
	}
	_, appErr := rt.appGroups.GetAppByName(ctx, previewName)
	appExisted := appErr == nil
	if isGroupedPreviewSource(gs) && err != nil {
		// Members live under the group, so a stack that already has the name must not be joined.
		if taken, terr := rt.stackNameTaken(ctx, previewName); terr != nil {
			rt.logger.Error("api: create preview from image: name check failed", slog.String("error", terr.Error()), slog.String("app_name", appName))
			return nil, http.StatusInternalServerError, "internal error"
		} else if taken || appExisted {
			return nil, http.StatusConflict, fmt.Sprintf("%q is already an app", previewName)
		}
	}
	if err != nil || !existing.Occupies() {
		// A number must not land on an app that already has that name.
		if _, getErr := rt.apps.GetDesiredService(ctx, previewName); getErr == nil {
			return nil, http.StatusConflict, fmt.Sprintf("%q is already an app", previewName)
		} else if !errors.Is(getErr, store.ErrServiceNotFound) {
			rt.logger.Error("api: create preview from image: name check failed", slog.String("error", getErr.Error()), slog.String("app_name", appName))
			return nil, http.StatusInternalServerError, "internal error"
		}
	}

	preview, done, status, msg := rt.beginPreview(ctx, appName, gs, ev, false)
	if done {
		// A held row (limit reached) is not a created preview.
		return nil, status, msg
	}

	policy := rt.withPreviewSizeProfile(ctx, rt.previewSettings(ctx, appName))
	// A literal image has no placeholders, so the tag template yields it unchanged.
	policy.ImageTagTemplate = req.Image
	// The image is unverified, so it never gets the app's database, not even with the shared strategy.
	policy.DatabaseStrategy = store.PreviewDatabaseStrategyNone
	// The branch is caller-supplied and unverified, so it never selects branch env overrides or the host.
	vars := previewEnvVars{PRNumber: req.PRNumber, HeadSHA: req.SHA, Policy: policy, NoSecrets: true, Images: req.Images}
	wantDomain, hostErr := rt.previewDomainForBranch(ctx, appName, req.PRNumber, "")
	if hostErr != nil {
		preview.Status, preview.StatusReason = store.PreviewStatusFailed, "no preview host could be assigned"
		preview.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		if updErr := rt.previewEnvironments.UpdatePreviewEnvironment(ctx, *preview); updErr != nil {
			rt.logger.Error("api: create preview from image: mark failed failed", slog.String("error", updErr.Error()), slog.String("preview_id", preview.ID))
		}
		return nil, http.StatusInternalServerError, "deploy failed"
	}

	var usedDomain string
	var domainConflict bool
	err = rt.preGatePreviewContainer(ctx, appName, previewName, wantDomain, policy)
	if err == nil {
		usedDomain, domainConflict, err = rt.deployImagePreview(ctx, appName, previewName, gs, req, wantDomain, vars)
	}
	if err != nil {
		rt.logger.Error("api: create preview from image: deploy failed", slog.String("error", err.Error()), slog.String("app_name", appName), slog.Int("pr_number", req.PRNumber))
		// No git host notification: the SHA and pull request are unverified and the error text can name registries.
		reason, code, answer := "image deploy failed", http.StatusInternalServerError, "deploy failed"
		var refusal previewRefusal
		if errors.As(err, &refusal) {
			reason, code, answer = refusal.Error(), http.StatusConflict, refusal.Error()
		} else if errors.Is(err, docker.ErrImageNotFound) {
			// Names only the caller's own reference, never the registry's error text.
			answer = "an image was not found in its registry, check the name and tag"
			if req.Image != "" {
				answer = fmt.Sprintf("image %q was not found in its registry, check the name and tag", req.Image)
			}
			reason, code = answer, http.StatusUnprocessableEntity
		}
		preview.Status, preview.StatusReason = store.PreviewStatusFailed, reason
		preview.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		if updErr := rt.previewEnvironments.UpdatePreviewEnvironment(ctx, *preview); updErr != nil {
			rt.logger.Error("api: create preview from image: mark failed failed", slog.String("error", updErr.Error()), slog.String("preview_id", preview.ID))
		}
		return nil, code, answer
	}

	if _, environmentID, envErr := rt.ensurePreviewEnvironmentTier(ctx, appName); envErr != nil {
		rt.logger.Error("api: create preview from image: ensure environment tier failed", slog.String("error", envErr.Error()), slog.String("app_name", appName))
	} else if tagErr := rt.tagPreviewWithEnvironment(ctx, previewName, gs, environmentID); tagErr != nil {
		rt.logger.Error("api: create preview from image: tag environment failed", slog.String("error", tagErr.Error()), slog.String("app_name", appName))
	} else {
		preview.EnvironmentID = environmentID
	}

	undo := func() []string { return rt.removeImagePreviewService(ctx, previewName, appExisted) }
	if isGroupedPreviewSource(gs) {
		// The name was free or this row's own, so the whole group is this preview.
		undo = func() []string { return rt.teardownPreviewApp(ctx, previewName) }
	}
	notes, gateErr := rt.finishPreviewExposure(ctx, appName, previewName, usedDomain, policy)
	if gateErr != nil {
		left := rt.closePreviewExposure(ctx, appName, previewName, usedDomain, undo)
		preview.Status, preview.StatusReason = store.PreviewStatusFailed, "preview not published: "+gateErr.Error()
		preview.Domain = ""
		if len(left) > 0 {
			preview.Domain, preview.StatusReason = usedDomain, cleanupPendingReason(preview.StatusReason, left)
		}
		preview.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		if updErr := rt.previewEnvironments.UpdatePreviewEnvironment(ctx, *preview); updErr != nil {
			rt.logger.Error("api: create preview from image: mark failed failed", slog.String("error", updErr.Error()), slog.String("preview_id", preview.ID))
		}
		return nil, http.StatusInternalServerError, "preview gate failed"
	}
	preview.Status, preview.Domain, preview.StatusReason = store.PreviewStatusActive, usedDomain, strings.Join(notes, "; ")
	if !rt.previewContainerRunning(ctx, previewName) {
		preview.StatusReason = previewNotRunningReason(preview.StatusReason)
	}
	if domainConflict {
		preview.StatusReason = fmt.Sprintf("domain %q was already in use, preview deployed without a domain", wantDomain)
	}
	preview.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if err := rt.previewEnvironments.UpdatePreviewEnvironment(ctx, *preview); err != nil {
		rt.logger.Error("api: create preview from image: finalize failed", slog.String("error", err.Error()), slog.String("app_name", appName))
		if errors.Is(err, store.ErrPreviewEnvironmentNotFound) {
			// The row was torn down meanwhile: do not leave a container with the parent's env behind.
			undo()
			return nil, http.StatusConflict, "the preview was removed while it deployed"
		}
		return nil, http.StatusInternalServerError, "internal error"
	}
	return preview, http.StatusCreated, ""
}

// previewRefusal is a deploy failure whose text names only what the caller sent or the app's own
// services, so it is safe to show; any other error can name registries.
type previewRefusal string

func (e previewRefusal) Error() string { return string(e) }

// isGroupedPreviewSource reports whether previews of gs start several services.
func isGroupedPreviewSource(gs store.GitSource) bool {
	return len(gs.Services) > 0 || gs.ComposePath != ""
}

// imagePreviewCandidates are the production services as they would run the sent images, for the
// deploy policy. An image for a service production does not have yet is judged like its siblings.
func imagePreviewCandidates(name string, parents []store.DesiredService, req createPreviewRequest) []store.DesiredService {
	if len(req.Images) == 0 {
		c := parents[0]
		c.Image = req.Image
		return []store.DesiredService{c}
	}
	out := make([]store.DesiredService, 0, len(req.Images))
	for _, key := range slices.Sorted(maps.Keys(req.Images)) {
		c := parents[0]
		for _, p := range parents {
			if p.Name == name+"-"+key {
				c = p
			}
		}
		c.Name, c.Image = name+"-"+key, req.Images[key]
		out = append(out, c)
	}
	return out
}

// imagePreviewServices is services with each sent image in place of its build. Every service that
// would need a build must have one, since an image preview has no source to build from.
func imagePreviewServices(services map[string]spec.Service, exclude string, images map[string]string) (map[string]spec.Service, error) {
	kept := withoutExcludedServices(services, exclude)
	for _, key := range slices.Sorted(maps.Keys(images)) {
		if _, ok := kept[key]; !ok {
			return nil, previewRefusal(fmt.Sprintf("previews of this app have no service named %q, they have: %s", key, strings.Join(slices.Sorted(maps.Keys(kept)), ", ")))
		}
	}
	out := make(map[string]spec.Service, len(kept))
	var missing []string
	for _, key := range slices.Sorted(maps.Keys(kept)) {
		svc := kept[key]
		if img, ok := images[key]; ok {
			svc.Build = spec.Build{Type: spec.BuildImage, Image: img}
		} else if svc.Build.Type != spec.BuildImage {
			missing = append(missing, key)
		}
		out[key] = svc
	}
	if len(missing) > 0 {
		return nil, previewRefusal("send an image for every service that is built, missing: " + strings.Join(missing, ", "))
	}
	return out, nil
}

// deployImagePreview starts the preview from images only.
func (rt *Router) deployImagePreview(ctx context.Context, appName, previewName string, gs store.GitSource, req createPreviewRequest, domain string, vars previewEnvVars) (usedDomain string, domainConflict bool, err error) {
	switch {
	case gs.ComposePath != "":
		dir, cleanup, err := rt.fetchProductionCompose(ctx, appName, gs)
		if err != nil {
			return "", false, err
		}
		defer cleanup()
		used, _, err := rt.deployPreviewCompose(ctx, appName, previewName, gs, dir, domain, vars)
		return used, false, err
	case len(gs.Services) > 0:
		if gs.Services, err = imagePreviewServices(gs.Services, vars.Policy.ExcludeServices, req.Images); err != nil {
			return "", false, err
		}
		return rt.deployPreviewMulti(ctx, appName, previewName, gs, "", req.SHA, domain, vars)
	default:
		return rt.deployPreviewSingle(ctx, appName, previewName, gs, "", req.SHA, domain, vars)
	}
}

// fetchProductionCompose checks out the production branch for its compose file. The caller's sha is
// unverified, so it never decides which file runs beside the images.
func (rt *Router) fetchProductionCompose(ctx context.Context, name string, gs store.GitSource) (string, func(), error) {
	if rt.gitSourceFetch == nil {
		return "", nil, errors.New("git deploys are not configured on this control plane")
	}
	fetchCtx, token := sourcecache.WithOffline(ctx), ""
	if gs.RepoURL != gitPushMirrorURL(name) {
		deployToken, scope, err := rt.deployCredentialAt(ctx, name, gs.RepoURL)
		if err != nil {
			return "", nil, fmt.Errorf("resolve deploy token: %w", err)
		}
		fetchCtx, token = sourcecache.WithScope(ctx, scope), deployToken
	}
	return rt.gitSourceFetch(withCommitSigningApp(fetchCtx, name), gs.RepoURL, productionBranch(gs), token)
}
