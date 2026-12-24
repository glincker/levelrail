package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/branchdeploy"
	"github.com/glincker/levelrail/internal/diskguard"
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
	// Type is dockerfile (default) or railpack.
	Type string `json:"type"`
	// Path is the Dockerfile inside the uploaded folder.
	Path string `json:"path,omitempty"`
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
	if req.Build.Type == "" {
		req.Build.Type = spec.BuildDockerfile
	}
	if req.Build.Type != spec.BuildDockerfile && req.Build.Type != spec.BuildRailpack {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("build.type must be %q or %q", spec.BuildDockerfile, spec.BuildRailpack))
		return
	}
	if rt.builder == nil || rt.branchDeploys == nil {
		writeError(w, http.StatusNotImplemented, "builds are not configured on this control plane")
		return
	}
	parent, err := rt.apps.GetDesiredService(ctx, name)
	if errors.Is(err, store.ErrServiceNotFound) {
		if _, cerr := rt.composeMembers(ctx, name); cerr == nil {
			writeError(w, http.StatusConflict, "folder previews support single-service apps only, not compose apps")
			return
		}
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: local preview: load app failed", err, slog.String("name", name))
		return
	}
	if refuseBuildOnly(w, *parent) {
		return
	}
	gs, ok := rt.localPreviewSource(w, r, name, req.Build)
	if !ok || rt.refuseUnsignedUpload(w, r, name) {
		return
	}
	meta, status, msg := rt.prepareUploadBuild(name, &triggerBuildRequest{UploadHash: req.UploadHash}, req.Build.Type)
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	slug := branchSlug(name, localPreviewPrefix+req.Name)
	if !rt.localPreviewGates(w, r, *parent, branchdeploy.AppName(name, slug)) {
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
		rt.runLocalPreview(ctx, name, gs, row, meta)
	}()
	writeJSON(w, http.StatusAccepted, res)
}

func (rt *Router) beginLocalPreview(ctx context.Context, name, branch, slug string, ev webhook.PushEvent) (*store.BranchDeploy, int, string) {
	if status, msg := rt.settleBranchDeploy(ctx, name, branch, slug, ev.After, time.Now().UTC()); status != 0 {
		return nil, status, msg
	}
	return rt.beginBranchDeploy(ctx, name, branch, slug, ev)
}

func (rt *Router) runLocalPreview(ctx context.Context, name string, gs store.GitSource, row *store.BranchDeploy, meta sourceupload.Meta) {
	host, hostErr := rt.branchDeployHost(ctx, name, row.Slug)
	rt.runBranchDeploy(ctx, name, gs, row, previewHostChoice{Host: host, Err: hostErr}, func(ctx context.Context) (string, func(), error) {
		dir, _, cleanup, err := rt.fetchUpload(ctx, name, uploadURLPrefix+meta.Hash)
		return dir, cleanup, err
	})
}

// localPreviewSource builds the settings a preview deploy reads. The uploaded folder decides how it
// is built, a connected repository only says which app shapes are not supported here.
func (rt *Router) localPreviewSource(w http.ResponseWriter, r *http.Request, name string, b localPreviewBuildConfig) (store.GitSource, bool) {
	gs := store.GitSource{ServiceName: name, Branch: webhook.DefaultBranch, BuildType: b.Type, BuildPath: b.Path}
	connected, err := rt.gitSources.GetGitSource(r.Context(), name)
	switch {
	case errors.Is(err, store.ErrGitSourceNotFound):
	case err != nil:
		rt.internalError(w, "api: local preview: load git source failed", err, slog.String("name", name))
		return gs, false
	case len(connected.Services) > 0 || connected.ComposePath != "" || isStaticPreviewSource(*connected):
		writeError(w, http.StatusConflict, "folder previews support single-service apps only, not static sites or multi-service apps")
		return gs, false
	default:
		gs.Branch, gs.Databases = productionBranch(*connected), connected.Databases
	}
	if _, err := gs.SpecBuild(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return gs, false
	}
	return gs, true
}

// refuseUnsignedUpload refuses an app that only runs signed commits: a folder carries no signature.
// A policy that cannot be read counts as required.
func (rt *Router) refuseUnsignedUpload(w http.ResponseWriter, r *http.Request, name string) bool {
	st, ok := rt.apps.(commitSigningStore)
	if !ok {
		return false
	}
	p, err := st.GetCommitSigning(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: local preview: load commit signing failed", err, slog.String("name", name))
		return true
	}
	if p.Required {
		writeError(w, http.StatusConflict, "this app only runs signed commits, so a folder cannot be previewed: push a signed commit to a branch instead")
	}
	return p.Required
}

// localPreviewGates are the checks a build of the parent runs, since the preview inherits its settings.
func (rt *Router) localPreviewGates(w http.ResponseWriter, r *http.Request, parent store.DesiredService, previewApp string) bool {
	guarded := parent
	guarded.Name = previewApp
	if rt.refuseLowDisk(w, diskguard.OpBuild) || rt.refuseNodeCritical(r.Context(), w, guarded, parent.Image, store.DeployAttemptSourceManual) {
		return false
	}
	if _, ok := rt.freezeGate(w, r, parent.Name, freezeOverride{}); !ok {
		return false
	}
	return !rt.refuseIfProtectedEnvironment(w, r, parent.Name, hintFolderPreviewProtected)
}
