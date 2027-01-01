package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/branchdeploy"
	"github.com/glincker/levelrail/internal/diskguard"
	"github.com/glincker/levelrail/internal/safego"
	"github.com/glincker/levelrail/internal/sourceupload"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

// localPreviewPrefix marks a branch deploy built from an uploaded folder. Git forbids ":" in a
// branch name, so a pushed branch never has it.
const localPreviewPrefix = "local:"

func isLocalPreviewBranch(branch string) bool { return strings.HasPrefix(branch, localPreviewPrefix) }

type createLocalPreviewRequest struct {
	// Name identifies the preview; sending it again updates the same one.
	Name string `json:"name"`
	// UploadHash is a directory sent before to POST /api/v1/apps/{name}/uploads.
	UploadHash string                  `json:"upload_hash"`
	Build      localPreviewBuildConfig `json:"build"`
}

type localPreviewBuildConfig struct {
	// Type is dockerfile or railpack for a one service app, compose for a compose app, static to
	// publish the folder as it is. Empty builds the folder the way the app itself is built.
	Type string `json:"type"`
	// Path is the Dockerfile or compose file inside the uploaded folder.
	Path string `json:"path,omitempty"`
}

// folderPreviewSlugMax leaves room for "<app>-br-<slug>-<service>" in one 63 character name.
const folderPreviewSlugMax = 24

// localPreviewPlan is how an uploaded folder is deployed. A compose app may have no compose path
// yet: the file is looked up once the folder is unpacked.
type localPreviewPlan struct {
	gs      store.GitSource
	compose bool
}

func (p localPreviewPlan) slug(name, branch string) string {
	if p.compose || len(p.gs.Services) > 0 {
		return branchdeploy.Slug(branch, min(branchdeploy.MaxSlugLen(name), folderPreviewSlugMax))
	}
	return branchSlug(name, branch)
}

// handleCreateLocalPreview handles POST /api/v1/apps/{name}/branch-deploys/local: a preview of an
// uploaded folder, with the limits, data rules and lifetime of a branch deploy.
func (rt *Router) handleCreateLocalPreview(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ctx := r.Context()
	req, ok := decodeJSON[createLocalPreviewRequest](w, r, 1<<16)
	if !ok {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || !previewBranchPattern.MatchString(req.Name) {
		writeError(w, http.StatusBadRequest, "name must be 1 to 200 letters, digits, dots, dashes, underscores or slashes")
		return
	}
	switch req.Build.Type {
	case "", spec.BuildDockerfile, spec.BuildRailpack, spec.BuildCompose, spec.BuildStatic:
	default:
		writeError(w, http.StatusBadRequest, fmt.Sprintf("build.type must be %q, %q, %q, %q or empty", spec.BuildDockerfile, spec.BuildRailpack, spec.BuildCompose, spec.BuildStatic))
		return
	}
	if rt.builder == nil || rt.branchDeploys == nil {
		writeError(w, http.StatusNotImplemented, "builds are not configured on this control plane")
		return
	}
	parents, err := rt.previewParents(ctx, name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: local preview: load app failed", err, slog.String("name", name))
		return
	}
	for _, p := range parents {
		if refuseBuildOnly(w, p) {
			return
		}
	}
	plan, ok := rt.localPreviewSource(w, r, name, req.Build, parents[0].Name != name)
	if !ok || rt.refuseUnsignedUpload(w, r, name) {
		return
	}
	// The type only rules out builds that need a repository, which plan already did.
	meta, status, msg := rt.prepareUploadBuild(name, &triggerBuildRequest{UploadHash: req.UploadHash}, spec.BuildDockerfile)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	slug := plan.slug(name, localPreviewPrefix+req.Name)
	if !rt.localPreviewGates(w, r, name, parents, branchdeploy.AppName(name, slug)) {
		return
	}

	release, free := tryLockAppName(branchDeployLockKey(name, slug))
	if !free {
		writeError(w, http.StatusConflict, "this preview is still being changed, try again when it is done")
		return
	}
	// Detached from the request, so closing the terminal does not strand a row in deploying.
	ctx = context.WithoutCancel(ctx)
	ev := webhook.PushEvent{After: meta.Hash[:40], HeadMessage: fmt.Sprintf("Sent by %s, %d files", rt.accessActor(r).name, meta.Files)}
	row, status, msg := rt.beginLocalPreview(ctx, name, localPreviewPrefix+req.Name, slug, ev)
	if row == nil {
		release()
		if status < http.StatusBadRequest {
			status = http.StatusConflict
		}
		writeError(w, status, strings.TrimSpace(msg))
		return
	}
	res := rt.toBranchDeployResource(ctx, *row, branchDeployTTL())
	rt.previewDeploys.Add(1)
	go func() {
		defer rt.previewDeploys.Done()
		defer release()
		defer safego.RecoverThen("local preview", func() { rt.failBranchDeploy(ctx, row, panicRunMessage) })
		rt.runLocalPreview(ctx, name, plan, row, meta)
	}()
	writeJSON(w, http.StatusAccepted, res)
}

func (rt *Router) beginLocalPreview(ctx context.Context, name, branch, slug string, ev webhook.PushEvent) (*store.BranchDeploy, int, string) {
	if status, msg := rt.settleBranchDeploy(ctx, name, branch, slug, ev.After, time.Now().UTC()); status != 0 {
		return nil, status, msg
	}
	return rt.beginBranchDeploy(ctx, name, branch, slug, ev)
}

func (rt *Router) runLocalPreview(ctx context.Context, name string, plan localPreviewPlan, row *store.BranchDeploy, meta sourceupload.Meta) {
	host, hostErr := rt.branchDeployHost(ctx, name, row.Slug)
	fetch := func(ctx context.Context) (string, func(), error) {
		dir, _, cleanup, err := rt.fetchUpload(ctx, name, uploadURLPrefix+meta.Hash)
		return dir, cleanup, err
	}
	gs := plan.gs
	if plan.compose {
		root, rel, cleanup, err := rt.unpackComposePreview(ctx, name, row.ID, gs.ComposePath, fetch)
		if err != nil {
			rt.logger.Warn("api: local preview: compose folder refused", slog.String("error", err.Error()), slog.String("name", name))
			rt.failBranchDeploy(ctx, row, err.Error())
			return
		}
		defer cleanup()
		gs.ComposePath = rel
		fetch = func(context.Context) (string, func(), error) { return root, func() {}, nil }
	}
	rt.runBranchDeploy(ctx, name, gs, row, previewHostChoice{Host: host, Err: hostErr}, fetch)
}

// unpackComposePreview unpacks an uploaded compose project and finds its compose file. Files that
// usually carry secrets are refused, since a compose file can copy any of them into a container.
func (rt *Router) unpackComposePreview(ctx context.Context, name, id, want string, fetch branchSourceFetch) (root, rel string, cleanup func(), err error) {
	dir, cleanup, err := fetch(ctx)
	if err != nil {
		return "", "", nil, fmt.Errorf("fetch source: %w", err)
	}
	if root, rel, err = locateUploadCompose(dir, want); err == nil {
		if status, msg := rt.checkUploadedSource(ctx, name, id, root); status != 0 {
			err = errors.New(msg)
		}
	}
	if err != nil {
		cleanup()
		return "", "", nil, err
	}
	return root, rel, cleanup, nil
}

// previewParents returns the services a preview of name copies: its own service row, or every
// member of a multi-service or compose app. ErrServiceNotFound means there is no such app.
func (rt *Router) previewParents(ctx context.Context, name string) ([]store.DesiredService, error) {
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if err == nil {
		return []store.DesiredService{*svc}, nil
	}
	if !errors.Is(err, store.ErrServiceNotFound) {
		return nil, err
	}
	return rt.composeMembers(ctx, name)
}

// localPreviewSource builds the settings a preview deploy reads. The app decides its shape, so a
// folder never turns a stack into one container. grouped is an app without a service row of its own.
func (rt *Router) localPreviewSource(w http.ResponseWriter, r *http.Request, name string, b localPreviewBuildConfig, grouped bool) (localPreviewPlan, bool) {
	refuse := func(status int, msg string) (localPreviewPlan, bool) {
		writeError(w, status, msg)
		return localPreviewPlan{}, false
	}
	gs := store.GitSource{ServiceName: name, Branch: webhook.DefaultBranch, BuildType: b.Type, BuildPath: b.Path}
	connected, err := rt.gitSources.GetGitSource(r.Context(), name)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		connected = nil
	} else if err != nil {
		rt.internalError(w, "api: local preview: load git source failed", err, slog.String("name", name))
		return localPreviewPlan{}, false
	}
	static, isCompose := false, false
	if connected != nil {
		gs.Branch, gs.Databases = productionBranch(*connected), connected.Databases
		static, isCompose = isStaticPreviewSource(*connected), connected.ComposePath != ""
	}
	if connected != nil && len(connected.Services) > 0 {
		if b.Type == spec.BuildCompose || b.Type == spec.BuildStatic {
			return refuse(http.StatusConflict, "this app runs several services from its app.yaml, leave build.type empty")
		}
		return localPreviewPlan{gs: *connected}, true
	}
	if !isCompose && grouped {
		if isCompose, err = rt.hasComposeRevision(r.Context(), name); err != nil {
			rt.internalError(w, "api: local preview: load compose file failed", err, slog.String("name", name))
			return localPreviewPlan{}, false
		}
		if !isCompose {
			return refuse(http.StatusConflict, "this app has several services and no connected repository or compose file that says how to build them, connect its repository first")
		}
	}
	if isCompose {
		if b.Type == spec.BuildStatic {
			return refuse(http.StatusConflict, "this is a compose app, so a static site cannot be previewed on it")
		}
		gs.BuildType, gs.BuildPath = "", ""
		if connected != nil {
			gs = *connected
		}
		if b.Type == spec.BuildCompose && b.Path != "" {
			if gs.ComposePath, err = validateComposeRepoPath(b.Path); err != nil {
				return refuse(http.StatusBadRequest, err.Error())
			}
		}
		return localPreviewPlan{gs: gs, compose: true}, true
	}
	if b.Type == spec.BuildCompose {
		return refuse(http.StatusConflict, "this app runs one service, so a compose file cannot be previewed on it")
	}
	if !static && (b.Type == "" || b.Type == spec.BuildStatic) && connected == nil {
		if static, err = rt.staticSiteExists(r.Context(), name); err != nil {
			rt.internalError(w, "api: local preview: check static site failed", err, slog.String("name", name))
			return localPreviewPlan{}, false
		}
	}
	switch {
	case static && connected != nil:
		gs = *connected
		if b.Type == spec.BuildStatic {
			// The folder is the finished site, so the repository's build settings do not apply.
			gs.BuildPath, gs.BaseDirectory, gs.BuildCommand, gs.PublishDir = "", "", "", ""
		}
	case static:
		gs.BuildType = spec.BuildStatic
	case b.Type == spec.BuildStatic:
		return refuse(http.StatusConflict, "this app runs a container, so a static site cannot be previewed on it")
	case b.Type == "" && connected != nil:
		gs.BuildType, gs.BuildPath, gs.BaseDirectory = cmp.Or(connected.BuildType, spec.BuildDockerfile), connected.BuildPath, connected.BaseDirectory
	case b.Type == "":
		gs.BuildType = spec.BuildDockerfile
	}
	if _, err := gs.SpecBuild(); err != nil {
		return refuse(http.StatusBadRequest, err.Error())
	}
	return localPreviewPlan{gs: gs}, true
}

func (rt *Router) hasComposeRevision(ctx context.Context, name string) (bool, error) {
	revs := rt.composeRevisionStore()
	if revs == nil {
		return false, nil
	}
	_, err := revs.GetComposeRevision(ctx, name, 0)
	if errors.Is(err, store.ErrComposeRevisionNotFound) {
		return false, nil
	}
	return err == nil, err
}

// refuseUnsignedUpload refuses an app that only runs signed commits: a folder carries no signature.
// A policy that cannot be read counts as required, and one service's policy holds the whole app.
func (rt *Router) refuseUnsignedUpload(w http.ResponseWriter, r *http.Request, name string) bool {
	policies, err := rt.requiredCommitSigning(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: local preview: load commit signing failed", err, slog.String("name", name))
		return true
	}
	if len(policies) == 0 {
		return false
	}
	writeError(w, http.StatusConflict, "this app only runs signed commits, so a folder cannot be previewed: push a signed commit to a branch instead")
	return true
}

// localPreviewGates are the checks a build of the parent runs, since the preview inherits its settings.
func (rt *Router) localPreviewGates(w http.ResponseWriter, r *http.Request, name string, parents []store.DesiredService, previewApp string) bool {
	guarded := parents[0]
	guarded.Name = previewApp
	if rt.refuseLowDisk(w, diskguard.OpBuild) || rt.refuseNodeCritical(r.Context(), w, guarded, parents[0].Image, store.DeployAttemptSourceManual) {
		return false
	}
	return rt.previewParentGates(w, r, name, parents, hintFolderPreviewProtected)
}

// previewParentGates checks freeze and protection of the app and of every service it is made of:
// one protected member holds the whole stack.
func (rt *Router) previewParentGates(w http.ResponseWriter, r *http.Request, name string, parents []store.DesiredService, hint string) bool {
	names := []string{name}
	for _, p := range parents {
		if p.Name != name {
			names = append(names, p.Name)
		}
	}
	for _, n := range names {
		if !rt.deployGateWithHint(w, r, n, hint) {
			return false
		}
	}
	return true
}
