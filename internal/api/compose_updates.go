package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imageupdate"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/cronexpr"
)

type composeUpdatePolicyStore interface {
	GetComposeUpdatePolicy(ctx context.Context, appID string) (store.ComposeUpdatePolicy, error)
	SetComposeUpdatePolicy(ctx context.Context, p store.ComposeUpdatePolicy) error
	RecordComposeUpdateRun(ctx context.Context, appID, result string, at time.Time) error
}

type composeServiceUpdate struct {
	Service       string `json:"service"`
	Image         string `json:"image"`
	Available     bool   `json:"available"`
	LatestTag     string `json:"latest_tag,omitempty"`
	NextMajorTag  string `json:"next_major_tag,omitempty"`
	DigestMoved   bool   `json:"digest_moved,omitempty"`
	CurrentDigest string `json:"current_digest,omitempty"`
	LatestDigest  string `json:"latest_digest,omitempty"`
	TargetImage   string `json:"target_image,omitempty"`
	ChangelogURL  string `json:"changelog_url,omitempty"`
	Skipped       string `json:"skipped,omitempty"`
}

type composeUpdatePolicyResource struct {
	Auto          bool   `json:"auto"`
	WindowCron    string `json:"window_cron,omitempty"`
	WindowMinutes int    `json:"window_minutes,omitempty"`
	LastResult    string `json:"last_result,omitempty"`
	LastRunAt     string `json:"last_run_at,omitempty"`
}

type composeUpdatesResponse struct {
	AppID      string                      `json:"app_id"`
	Revision   int                         `json:"revision"`
	GitManaged bool                        `json:"git_managed,omitempty"`
	Services   []composeServiceUpdate      `json:"services"`
	Policy     composeUpdatePolicyResource `json:"policy"`
}

type composeUpdatesApplyRequest struct {
	Services []string `json:"services"`
	Revision int      `json:"revision,omitempty"`
}

func (rt *Router) registerComposeUpdateRoutes(mux *http.ServeMux) {
	// ref: 88c2c28d3455
	// Image updates available for a stack and its update policy.
	mux.HandleFunc("GET /api/v1/apps/{name}/compose/updates", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetComposeUpdates))
	// Deploys the selected image updates as a new stack revision.
	mux.HandleFunc("POST /api/v1/apps/{name}/compose/updates/apply", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleApplyComposeUpdates))
	// Sets how a stack takes image updates.
	mux.HandleFunc("PUT /api/v1/apps/{name}/compose/updates/policy", rt.requireAbilityForResource(AbilityDeploy, appResourceFromPath, rt.handleSetComposeUpdatePolicy))
}

// latestComposeRevision writes its own error and returns false when there is no file to check.
func (rt *Router) latestComposeRevision(w http.ResponseWriter, r *http.Request, appID string) (store.ComposeRevision, []store.DesiredService, bool) {
	revs := rt.composeRevisionStore()
	if revs == nil {
		writeError(w, http.StatusNotImplemented, "compose history is not available on this store")
		return store.ComposeRevision{}, nil, false
	}
	members, err := rt.appGroups.ListServicesByApp(r.Context(), appID)
	if err != nil {
		rt.internalError(w, "api: compose updates: list services failed", err, slog.String("app", appID))
		return store.ComposeRevision{}, nil, false
	}
	rev, err := revs.GetComposeRevision(r.Context(), appID, 0)
	if errors.Is(err, store.ErrComposeRevisionNotFound) || (err == nil && len(members) == 0) {
		writeError(w, http.StatusNotFound, "this app has no compose file")
		return store.ComposeRevision{}, nil, false
	}
	if err != nil {
		rt.internalError(w, "api: compose updates: load revision failed", err, slog.String("app", appID))
		return store.ComposeRevision{}, nil, false
	}
	return rev, members, true
}

// composeServiceUpdates asks the registries about every service image in the file, in service order.
func (rt *Router) composeServiceUpdates(ctx context.Context, appID string, rev store.ComposeRevision, members []store.DesiredService) ([]composeServiceUpdate, error) {
	images, err := imageupdate.ComposeImages([]byte(rev.Compose))
	if err != nil {
		return nil, err
	}
	byName := make(map[string]store.DesiredService, len(members))
	for _, m := range members {
		byName[m.Name] = m
	}
	keys := make([]string, 0, len(images))
	for k := range images {
		if _, ok := byName[appID+"-"+k]; ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	out := make([]composeServiceUpdate, 0, len(keys))
	for _, k := range keys {
		out = append(out, rt.composeServiceUpdate(ctx, k, images[k], byName[appID+"-"+k]))
	}
	return out, nil
}

func (rt *Router) composeServiceUpdate(ctx context.Context, key, image string, svc store.DesiredService) composeServiceUpdate {
	u := composeServiceUpdate{Service: key, Image: image}
	switch {
	case svc.ImageIDRef != "":
		u.Skipped = "built from source"
	case strings.Contains(image, "$"):
		u.Skipped = "image comes from a variable"
	case rt.imageResolver == nil:
		u.Skipped = "no image resolver is configured"
	}
	if u.Skipped != "" {
		return u
	}
	u.ChangelogURL = imageupdate.ChangelogURL(image)
	repo, tag, digest := imageupdate.SplitImage(image)
	if tag == "" && digest != "" {
		u.Skipped = "pinned to a digest with no tag"
		return u
	}
	if tag == "" {
		tag = "latest"
	}
	tagRef := imageupdate.JoinImage(repo, tag, "")
	trigger := rt.imageTrigger(ctx, svc, true, "stack image update")
	auth := trigger.AuthFor(ctx, tagRef)
	if _, _, ok := imageupdate.ParseTag(tag); ok {
		lister := rt.imageTagLister
		if lister == nil {
			lister = imageupdate.HTTPTagLister{}
		}
		tags, err := lister.ListTags(ctx, tagRef, auth)
		if err != nil {
			rt.logger.Warn("api: compose updates: list tags failed", slog.String("service", svc.Name), slog.String("error", err.Error()))
			u.Skipped = "the registry could not be reached"
			return u
		}
		u.LatestTag, u.NextMajorTag = imageupdate.StackCandidates(tags, tag)
	}
	if u.LatestTag != "" {
		u.Available, u.TargetImage = true, imageupdate.JoinImage(repo, u.LatestTag, "")
		current := tag
		if d := rt.runningDigest(ctx, image, svc); d != "" {
			current = d
		}
		rt.labelChangelog(ctx, &u, tagRef, current, u.LatestTag, auth)
		return u
	}
	remote, err := rt.imageResolver.ResolveImage(ctx, tagRef, auth, true)
	if err != nil {
		rt.logger.Warn("api: compose updates: resolve failed", slog.String("service", svc.Name), slog.String("error", err.Error()))
		u.Skipped = "the registry could not be reached"
		return u
	}
	u.LatestDigest = remote.Digest
	u.CurrentDigest = rt.runningDigest(ctx, image, svc)
	if remote.Digest != "" && u.CurrentDigest != "" && remote.Digest != u.CurrentDigest {
		u.Available, u.DigestMoved = true, true
		u.TargetImage = imageupdate.JoinImage(repo, tag, remote.Digest)
		rt.labelChangelog(ctx, &u, tagRef, u.CurrentDigest, remote.Digest, auth)
	}
	return u
}

type imageSourceReader interface {
	SourceInfo(ctx context.Context, ref, want string, auth *docker.RegistryAuth) (imageupdate.ImageSource, error)
}

// labelChangelog replaces the registry page with the source the image names, when it names one.
func (rt *Router) labelChangelog(ctx context.Context, u *composeServiceUpdate, ref, current, latest string, auth *docker.RegistryAuth) {
	var reader imageSourceReader = imageupdate.HTTPTagLister{}
	if rt.imageTagLister != nil {
		r, ok := rt.imageTagLister.(imageSourceReader)
		if !ok {
			return
		}
		reader = r
	}
	to, err := reader.SourceInfo(ctx, ref, latest, auth)
	if err != nil || to.URL == "" {
		return
	}
	from, err := reader.SourceInfo(ctx, ref, current, auth)
	if err != nil {
		from = imageupdate.ImageSource{}
	}
	if link := imageupdate.SourceChangelogURL(from, to); link != "" {
		u.ChangelogURL = link
	}
}

// runningDigest is the digest the file or service pins, else what the last successful deploy resolved.
func (rt *Router) runningDigest(ctx context.Context, image string, svc store.DesiredService) string {
	if d := docker.ImageDigestOf(image); d != "" {
		return d
	}
	if d := docker.ImageDigestOf(svc.Image); d != "" {
		return d
	}
	digest := ""
	err := rt.walkDeployAttempts(ctx, svc.Name, func(a store.DeployAttempt) bool {
		if a.Status == store.DeployAttemptStatusSucceeded && a.Image == svc.Image && a.ImageDigest != "" {
			digest = a.ImageDigest
		}
		return digest != ""
	})
	if err != nil {
		rt.logger.Warn("api: compose updates: list deploys failed", slog.String("service", svc.Name), slog.String("error", err.Error()))
		return ""
	}
	return digest
}

func (rt *Router) composeUpdatePolicy(ctx context.Context, appID string) (composeUpdatePolicyResource, error) {
	st, ok := rt.apps.(composeUpdatePolicyStore)
	if !ok {
		return composeUpdatePolicyResource{}, nil
	}
	p, err := st.GetComposeUpdatePolicy(ctx, appID)
	if err != nil {
		return composeUpdatePolicyResource{}, err
	}
	return composeUpdatePolicyResource{Auto: p.Auto, WindowCron: p.WindowCron, WindowMinutes: p.WindowMinutes, LastResult: p.LastResult, LastRunAt: p.LastRunAt}, nil
}

func (rt *Router) composeGitManaged(ctx context.Context, appID string) bool {
	if rt.gitSources == nil {
		return false
	}
	gs, err := rt.gitSources.GetGitSource(ctx, appID)
	return err == nil && gs.ComposePath != ""
}

// handleGetComposeUpdates handles GET /api/v1/apps/{name}/compose/updates.
func (rt *Router) handleGetComposeUpdates(w http.ResponseWriter, r *http.Request) {
	appID := r.PathValue("name")
	rev, members, ok := rt.latestComposeRevision(w, r, appID)
	if !ok {
		return
	}
	services, err := rt.composeServiceUpdates(r.Context(), appID, rev, members)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	policy, err := rt.composeUpdatePolicy(r.Context(), appID)
	if err != nil {
		rt.internalError(w, "api: compose updates: load policy failed", err, slog.String("app", appID))
		return
	}
	writeJSON(w, http.StatusOK, composeUpdatesResponse{
		AppID: appID, Revision: rev.Revision, GitManaged: rt.composeGitManaged(r.Context(), appID), Services: services, Policy: policy,
	})
}

// handleSetComposeUpdatePolicy handles PUT /api/v1/apps/{name}/compose/updates/policy.
func (rt *Router) handleSetComposeUpdatePolicy(w http.ResponseWriter, r *http.Request) {
	st, ok := rt.apps.(composeUpdatePolicyStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "stack update policies are not available on this store")
		return
	}
	var req composeUpdatePolicyResource
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if (req.WindowCron == "") != (req.WindowMinutes == 0) || req.WindowMinutes < 0 {
		writeError(w, http.StatusBadRequest, "set window_cron and a positive window_minutes together, or neither")
		return
	}
	if req.WindowCron != "" {
		if _, err := cronexpr.Parse(req.WindowCron); err != nil {
			writeError(w, http.StatusBadRequest, "invalid window_cron: "+err.Error())
			return
		}
	}
	appID := r.PathValue("name")
	if _, _, ok := rt.latestComposeRevision(w, r, appID); !ok {
		return
	}
	if err := st.SetComposeUpdatePolicy(r.Context(), store.ComposeUpdatePolicy{AppID: appID, Auto: req.Auto, WindowCron: req.WindowCron, WindowMinutes: req.WindowMinutes}); err != nil {
		rt.internalError(w, "api: compose updates: save policy failed", err, slog.String("app", appID))
		return
	}
	policy, err := rt.composeUpdatePolicy(r.Context(), appID)
	if err != nil {
		rt.internalError(w, "api: compose updates: reload policy failed", err, slog.String("app", appID))
		return
	}
	writeJSON(w, http.StatusOK, policy)
}

// handleApplyComposeUpdates handles POST /api/v1/apps/{name}/compose/updates/apply: the images are
// picked server side and deployed as a new revision, which compose rollback undoes.
func (rt *Router) handleApplyComposeUpdates(w http.ResponseWriter, r *http.Request) {
	var req composeUpdatesApplyRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if len(req.Services) == 0 {
		writeError(w, http.StatusBadRequest, "name at least one service")
		return
	}
	appID := r.PathValue("name")
	if _, ok := rt.freezeGate(w, r, appID, freezeOverride{}); !ok {
		return
	}
	mu := composeGitLock(appID)
	mu.Lock()
	defer mu.Unlock()
	applied, resp, ok := rt.applyComposeUpdates(w, r, appID, req, composeDeployOpts{})
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"app_id": appID, "applied": applied, "deploy": resp})
}

// applyComposeUpdates runs under composeGitLock. False means a response was written.
func (rt *Router) applyComposeUpdates(w http.ResponseWriter, r *http.Request, appID string, req composeUpdatesApplyRequest, opts composeDeployOpts) ([]composeServiceUpdate, composeDeployResponse, bool) {
	var none composeDeployResponse
	rev, members, ok := rt.latestComposeRevision(w, r, appID)
	if !ok {
		return nil, none, false
	}
	if req.Revision != 0 && req.Revision != rev.Revision {
		writeError(w, http.StatusConflict, "the compose file changed since you checked, check again")
		return nil, none, false
	}
	found, err := rt.composeServiceUpdates(r.Context(), appID, rev, members)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return nil, none, false
	}
	images := map[string]string{}
	var applied []composeServiceUpdate
	for _, key := range req.Services {
		i := slices.IndexFunc(found, func(u composeServiceUpdate) bool { return u.Service == key })
		if i < 0 || !found[i].Available {
			writeError(w, http.StatusConflict, "no update is available for service "+key)
			return nil, none, false
		}
		if _, dup := images[key]; !dup {
			images[key] = found[i].TargetImage
			applied = append(applied, found[i])
		}
	}
	body, err := imageupdate.RewriteImages([]byte(rev.Compose), images)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return nil, none, false
	}
	grants, ok := rt.rollbackCapGrants(w, r, appID, rev.TemplateID)
	if !ok {
		return nil, none, false
	}
	opts.saved, err = rt.loadComposeVariables(r.Context(), appID, rev.Revision)
	if err != nil {
		rt.internalError(w, "api: compose updates: load variables failed", err, slog.String("app", appID))
		return nil, none, false
	}
	var added []string
	opts.profiles, opts.templateID, opts.source = rev.Profiles, rev.TemplateID, store.ComposeRevisionSourceUpdate
	opts.capGrants, opts.dropUngrantedCaps, opts.addedCaps = grants, rev.TemplateID != "", &added
	resp, ok := rt.deployComposeBody(w, r, appID, body, opts)
	if !ok {
		return nil, none, false
	}
	rt.auditAddedCapabilities(r, appID, rev.TemplateID, "compose_update", added)
	return applied, resp, true
}

// AutoApplyComposeUpdates is the unattended path: inside the window it applies same-major and
// moved-digest updates, and only when every member could be deployed by hand without a gate.
func (rt *Router) AutoApplyComposeUpdates(ctx context.Context, appID string) (string, error) {
	st, ok := rt.apps.(composeUpdatePolicyStore)
	if !ok {
		return "", errors.New("stack update policies are not available on this store")
	}
	p, err := st.GetComposeUpdatePolicy(ctx, appID)
	if err != nil {
		return "", err
	}
	if !p.Auto || !inUpdateWindow(p.WindowCron, p.WindowMinutes, time.Now()) {
		return "outside the update window", nil
	}
	result, err := rt.autoApplyComposeUpdates(ctx, appID)
	if err != nil {
		result = "failed: " + err.Error()
	}
	if recErr := st.RecordComposeUpdateRun(ctx, appID, result, time.Now()); recErr != nil {
		rt.logger.Warn("api: compose updates: record run failed", slog.String("app", appID), slog.String("error", recErr.Error()))
	}
	return result, err
}

func (rt *Router) autoApplyComposeUpdates(ctx context.Context, appID string) (string, error) {
	// A git stack would be overwritten by its next push.
	if rt.composeGitManaged(ctx, appID) {
		return "skipped: the stack deploys from git", nil
	}
	mu := composeGitLock(appID)
	mu.Lock()
	defer mu.Unlock()
	members, err := rt.appGroups.ListServicesByApp(ctx, appID)
	if err != nil {
		return "", fmt.Errorf("list services: %w", err)
	}
	for _, m := range members {
		// Built services are never updated, so their source reason does not hold the stack back.
		m.ImageIDRef = ""
		if skip := rt.imageUpdateSkipReason(ctx, m); skip != "" {
			return "skipped: " + skip, nil
		}
	}
	// A push-like deploy has no caller: it may keep claims but not add a wildcard or a platform host.
	claimCtx := withSystemDeploy(store.WithPlatformHosts(store.WithDomainClaimCaller(ctx, func() bool { return false }, ""), rt.platformHostSet))
	req := httptest.NewRequestWithContext(claimCtx, http.MethodPost, "/api/v1/apps/"+url.PathEscape(appID)+"/compose", nil)
	rec := httptest.NewRecorder()
	rev, latest, ok := rt.latestComposeRevision(rec, req, appID)
	if !ok {
		return "", errors.New(importErrorText(rec.Body.Bytes()))
	}
	found, err := rt.composeServiceUpdates(ctx, appID, rev, latest)
	if err != nil {
		return "", err
	}
	var keys []string
	for _, u := range found {
		if u.Available {
			keys = append(keys, u.Service)
		}
	}
	if len(keys) == 0 {
		return imageUpdateUpToDate, nil
	}
	rec = httptest.NewRecorder()
	applied, _, ok := rt.applyComposeUpdates(rec, req, appID, composeUpdatesApplyRequest{Services: keys, Revision: rev.Revision}, composeDeployOpts{actor: "image-update", noCaller: true})
	if !ok {
		return "", errors.New(importErrorText(rec.Body.Bytes()))
	}
	return fmt.Sprintf("updated %d service(s)", len(applied)), nil
}
