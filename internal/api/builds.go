package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/gitsshkey"
	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/sourceupload"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// Builder is the surface the manual build trigger handler
// (handleTriggerBuild) needs from internal/deploy.Pipeline, the exact
// same narrow-interface shape internal/webhook.Deployer already
// establishes for the identical method, so both call sites can be
// satisfied by the one real *deploy.Pipeline cmd/levelrail/main.go
// builds. *deploy.Pipeline satisfies this structurally.
type Builder interface {
	Deploy(ctx context.Context, req deploy.Request, progress func(build.ProgressEvent)) (string, error)
	// DeploySpec is handleDeploySpec's (apps_multi.go) own narrow need:
	// the multi-service fan-out entry point. Same *deploy.Pipeline
	// satisfies both methods, so this stays one interface rather than a
	// second router field, the same "one concrete type, one interface"
	// shape every other narrow store/builder interface in this codebase
	// already follows.
	DeploySpec(ctx context.Context, req deploy.MultiRequest, progress func(serviceKey string, ev build.ProgressEvent)) ([]deploy.ServiceOutcome, error)
}

// fetchFunc fetches repoURL at ref to a local directory, authenticating
// with token when non-empty (see tokenForRepo), and returns the
// directory, the full commit hash ref resolved to, and a cleanup func
// that removes it. ref is a general git revision (branch, tag, or commit
// hash, resolved via gitCheckout's own ResolveRevision call), unlike
// internal/webhook's own always-a-full-SHA fetchFunc, so the resolved
// hash is the only thing callers can safely tag a built image with: a
// branch name moves, and reusing it as a tag silently retags it onto
// newer content, orphaning the previous build as a rollback target.
type fetchFunc func(ctx context.Context, repoURL, ref, token string) (dir string, commit string, cleanup func(), err error)

// triggerBuildBuildInput is the build.* sub-object of
// triggerBuildRequest, matching the same fields app.yaml's own build:
// block has (internal/spec.Build): type, path, and image.
type triggerBuildBuildInput struct {
	// Type defaults to spec.BuildDockerfile when empty. handleTriggerBuild
	// accepts every build.type internal/deploy.Pipeline.Deploy has a real
	// case for (dockerfile, railpack, static, image); only compose (and
	// any unrecognized value) is rejected, since Pipeline's own switch
	// statement still returns a clear "not yet supported" error for that
	// one.
	Type string `json:"type,omitempty"`
	// Path is only meaningful for build.type: dockerfile (the Dockerfile
	// location, relative to the checkout root) and build.type: static
	// (the built output directory to serve, relative to the checkout
	// root; see internal/deploy/static.go's deployStatic). It has no
	// meaning for build.type: railpack, whose own build.RailpackRequest
	// carries no path field at all (Railpack's provider detection always
	// runs against the checkout root), so handleTriggerBuild rejects a
	// railpack request that sets one rather than silently ignoring it.
	Path string `json:"path,omitempty"`
	// BaseDirectory scopes the build context (and Path, for dockerfile)
	// to a subdirectory of the checkout, for a monorepo where this
	// service doesn't live at the repo root. Meaningful for dockerfile,
	// railpack, and static; rejected for image below.
	BaseDirectory string `json:"base_directory,omitempty"`
	// Image is required for, and only meaningful for, build.type: image:
	// a prebuilt registry reference deployed as-is, no git checkout or
	// build at all (internal/deploy.Pipeline.deployImage). repo_url/ref
	// are not required on the request for this build type either, since
	// nothing gets cloned.
	Image string `json:"image,omitempty"`
	// Args are Dockerfile build-time ARG values, passed through to
	// BuildKit as --build-arg equivalents. Only meaningful for
	// build.type: dockerfile; handleTriggerBuild rejects a non-empty
	// value for any other build type, the same "fail loudly on a
	// meaningless field" pattern Path's own doc comment establishes for
	// railpack.
	Args map[string]string `json:"args,omitempty"`
	// StaticSPA serves index.html for unknown paths; for a static build it defaults to the connected git source's setting.
	StaticSPA bool `json:"static_spa,omitempty"`
}

// triggerBuildRequest is POST /api/v1/apps/{name}/builds's body: a git
// source (repo_url, ref) plus how to build it, everything
// internal/deploy.Pipeline needs beyond what the app's own already-saved
// desired state (store.DesiredService) already supplies. See
// specServiceFromDesired's doc comment for exactly which fields come
// from where and why: store.DesiredService has no column for any of
// repo_url/ref/build type/build path (confirmed via internal/store,
// internal/spec: no app in this codebase has a stored git or build
// config today), so this request body is the only way to supply them,
// every call, rather than a one-time stored setting a later call could
// omit.
type triggerBuildRequest struct {
	// Message says why, kept as the deploy's note.
	Message string `json:"message,omitempty"`
	// RepoURL is the git remote to clone, e.g.
	// "https://github.com/org/app.git". Required for every build.type
	// except image, which clones nothing (build.image is already a real,
	// already-pushed image reference).
	RepoURL string `json:"repo_url"`
	// Ref is the branch, tag, or commit hash to build, resolved via
	// gitCheckout's ResolveRevision call. Required for every build.type
	// except image, the same exception RepoURL's own doc comment gives.
	// The built image is tagged with the resolved commit hash, not with
	// this string (see fetchFunc).
	Ref string `json:"ref"`
	// ImageRepo is the image name without a tag, the same meaning
	// deploy.Request.ImageRepo already documents. Defaults to the app's
	// own name when empty, since (like RepoURL/Ref) nothing else stores
	// a per-app image repo naming policy today.
	ImageRepo string                 `json:"image_repo,omitempty"`
	Build     triggerBuildBuildInput `json:"build,omitempty"`
	// DetectedFramework is the human-readable framework name the wizard's
	// own pre-flight call to POST /api/v1/build/detect already reported
	// for this exact repo/ref, passed through here purely to be stored on
	// the resulting deploy_attempts row (see handleDetectFramework's own
	// doc comment): this handler never re-runs detection itself.
	DetectedFramework string `json:"detected_framework,omitempty"`
	// FromCache builds from the local source cache only and never contacts
	// the git host; it fails when the ref is not cached.
	FromCache bool `json:"from_cache,omitempty"`
	// UploadHash builds a directory previously sent to POST /api/v1/apps/{name}/uploads instead of a git checkout.
	UploadHash string `json:"upload_hash,omitempty"`
	// SourceURL is an https .zip or .tar.gz to download and publish; build.type static only.
	SourceURL string `json:"source_url,omitempty"`
	// InlineSource builds a pasted Dockerfile plus optional files, no git host or repository needed.
	InlineSource *inlineSourceInput `json:"inline_source,omitempty"`
	// NoCache disables the BuildKit layer cache; only build.type "dockerfile" supports it.
	NoCache bool `json:"no_cache,omitempty"`
	// RerunOf is the deploy attempt of this app that this build retries or rebuilds.
	RerunOf string `json:"rerun_of,omitempty"`
	freezeOverride
}

// triggerBuildResponse is POST /api/v1/apps/{name}/builds's success
// body: just the deploy_attempts row's id (same "id" tag
// deployAttemptResource uses), since the build hasn't run yet by the
// time this returns. Poll GET .../deploy-attempts or tail
// GET .../deploys/{id}/logs for progress and outcome.
type triggerBuildResponse struct {
	ID string `json:"id,omitempty"`
	// Warning says the deploy message was not kept.
	Warning string `json:"warning,omitempty"`
	// Status is "queued" when the build waits behind another deploy, with
	// QueuePosition and WaitReason saying why; empty when it started at once.
	Status        string `json:"status,omitempty"`
	QueuePosition int    `json:"queue_position,omitempty"`
	WaitReason    string `json:"wait_reason,omitempty"`
	// WaitingForNode is set, with status "held", when the build waits for the app's offline server.
	WaitingForNode *nodeWaitResource `json:"waiting_for_node,omitempty"`
	// GitSourceNote says what the build did to the app's git source: connected it, or kept a different one.
	GitSourceNote string `json:"git_source_note,omitempty"`
	// Webhook is set when the build connected a new git source: whether push-to-deploy is on.
	Webhook *pushWebhookStatus `json:"webhook,omitempty"`
}

// isGitHubHTTPSRepoURL reports whether repoURL is an https remote on
// instanceHost: the only shape a GitHub App installation token can
// authenticate a clone against. instanceHost is github.com for the
// public GitHub App, or a GitHub Enterprise Server host for a
// self-hosted connection (store.GitHubAppConnection.InstanceURL).
func isGitHubHTTPSRepoURL(repoURL, instanceHost string) bool {
	u, err := url.Parse(repoURL)
	return err == nil && u.Scheme == "https" && u.Host == instanceHost
}

// sameRepoURL ignores a trailing slash or ".git" suffix.
func sameRepoURL(a, b string) bool {
	norm := func(s string) string {
		return strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(s, "/"), ".git"))
	}
	return norm(a) == norm(b)
}

// storedGitSourceToken returns name's connected git-source PAT when its
// stored repo URL matches repoURL, empty otherwise (never an error: a
// miss here just falls through to tokenForRepo's GitHub App path).
func (rt *Router) storedGitSourceToken(ctx context.Context, name, repoURL string) string {
	if rt.gitSources == nil || rt.gitSourceSecrets == nil {
		return ""
	}
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if err != nil || gs == nil || !sameRepoURL(gs.RepoURL, repoURL) {
		return ""
	}
	secretsKey := store.GitSourceSecretsKey(name)
	exists, err := rt.gitSourceSecrets.Exists(ctx, secretsKey, gitSourceTokenKey)
	if err != nil || !exists {
		return ""
	}
	token, err := rt.gitSourceSecrets.Resolve(ctx, secretsKey, gitSourceTokenKey)
	if err != nil {
		return ""
	}
	return token
}

// storedGitSourceAppAuth reports whether name's stored git source may use
// the GitHub App; true when there is no source or it cannot be read.
func (rt *Router) storedGitSourceAppAuth(ctx context.Context, name string) bool {
	if name == "" || rt.gitSources == nil {
		return true
	}
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	return err != nil || gs == nil || gs.AppAuth
}

// sshTriggerRefusal explains why an ssh repo_url may not build, or is empty when
// it may: the URL must be the app's own connected source and a deploy key must exist.
func (rt *Router) sshTriggerRefusal(ctx context.Context, name, repoURL string) string {
	if rt.gitSources == nil {
		return "repo_url must use http or https"
	}
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if err != nil || gs == nil || !sameRepoURL(gs.RepoURL, repoURL) {
		return "an ssh repo_url must match the app's connected git source; connect it first"
	}
	if !rt.hasSSHDeployKey(ctx, name, repoURL) {
		return "this ssh repository has no deploy key yet; create one with the ssh-key command or API, add it to the repository, then build again"
	}
	return ""
}

// tokenForRepo resolves a token for repoURL: name's own stored
// git-source PAT first (scoped to that one app and repo already, so no
// extra permission check needed), else a minted GitHub App installation
// token when allowPrivateRepoAuth and possible, else empty.
func (rt *Router) tokenForRepo(ctx context.Context, name, repoURL string, allowPrivateRepoAuth bool) string {
	token, _ := rt.cloneCredential(ctx, name, repoURL, allowPrivateRepoAuth)
	return token
}

// cloneCredential is tokenForRepo plus a stable scope naming whose credential
// the token is (not the token value, which rotates), for source mirror keys.
func (rt *Router) cloneCredential(ctx context.Context, name, repoURL string, allowPrivateRepoAuth bool) (token, scope string) {
	// An SSH deploy key carries no token; the scope alone keeps its mirror private.
	if rt.hasSSHDeployKey(ctx, name, repoURL) {
		return "", "app:" + name
	}
	if t := rt.storedGitSourceToken(ctx, name, repoURL); t != "" {
		return t, "app:" + name
	}
	if t := rt.connectionCloneToken(ctx, name, repoURL); t != "" {
		return t, "app:" + name
	}
	if !allowPrivateRepoAuth || rt.githubAppSecrets == nil {
		return "", ""
	}
	// Outside a request there is no caller to check, so the stored source
	// records whether a team scoped writer set it.
	if _, inRequest := callerTeamScope(ctx); !inRequest && !rt.storedGitSourceAppAuth(ctx, name) {
		return "", ""
	}
	conn, err := rt.githubApp.GetGitHubAppConnection(ctx)
	if err != nil {
		return "", ""
	}
	instanceHost := "github.com"
	if u, parseErr := url.Parse(conn.InstanceURL); parseErr == nil && u.Host != "" {
		instanceHost = u.Host
	}
	if !isGitHubHTTPSRepoURL(repoURL, instanceHost) {
		return "", ""
	}

	connInstanceURL := conn.InstanceURL
	if connInstanceURL == "" {
		connInstanceURL = "https://github.com"
	}
	owner, repoName, ok := githubOwnerRepoFromURL(repoURL, connInstanceURL)
	if !ok {
		return "", ""
	}
	token, err = rt.mintGitHubAppCloneToken(ctx, owner, repoName)
	if err != nil {
		if !errors.Is(err, errGitHubAppNotConnected) && !errors.Is(err, errGitHubAppNotInstalled) {
			rt.logger.Error("api: mint github app installation token failed, falling back to an unauthenticated clone that will likely fail for a private repo",
				slog.String("error", err.Error()), slog.String("repo_url", redactURLCredentials(repoURL)))
		}
		return "", ""
	}
	return token, "ghapp:" + strings.ToLower(owner)
}

// triggerRepoAllowed keeps a team-scoped caller on the app's own connected
// repository, so a request URL cannot borrow another source's cached mirror.
func (rt *Router) triggerRepoAllowed(ctx context.Context, name, repoURL string) (bool, error) {
	if gitHubAppTokenAllowed(ctx) || rt.gitSources == nil {
		return true, nil
	}
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if errors.Is(err, store.ErrGitSourceNotFound) || (err == nil && gs == nil) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("load git source: %w", err)
	}
	return sameRepoURL(gs.RepoURL, repoURL), nil
}

// gitHubAppTokenAllowed reports whether the request's caller may be handed a
// GitHub App token. Team-scoped callers use their own deploy token or none;
// instance-level callers (and default-team members) keep the App.
func gitHubAppTokenAllowed(ctx context.Context) bool {
	scope, ok := callerTeamScope(ctx)
	return !ok || scope == nil || scope.instance
}

// GitSourceCloneToken resolves the clone credential for a git source's own
// repository for in-process callers outside this package (the pipeline
// engine's repo reads and builds): name's stored deploy token, else the
// connected GitHub App's installation token. repoURL must be the stored
// git source URL, never a request-supplied value, since this mints a live
// installation token. Empty when neither exists.
func (rt *Router) GitSourceCloneToken(ctx context.Context, name, repoURL string) string {
	return rt.tokenForRepo(ctx, name, repoURL, true)
}

// handleTriggerBuild handles POST /api/v1/apps/{name}/builds: builds an
// image from a git source and points the app's desired state at the
// result, through the same internal/deploy.Pipeline
// internal/webhook.Handler.ServeHTTP uses for a git-push-triggered
// deploy (see Builder's own doc comment). build.type: image is the one
// exception: no git source and no build at all, just build.image
// deployed as-is (internal/deploy.Pipeline.deployImage).
//
// Asynchronous: validates the request, records a deploy_attempts row
// (beginBuildDeployAttempt), and returns 202 with its id immediately,
// the same shape handleTriggerBackup already establishes for
// long-running work. The fetch and build run in a goroutine against
// context.Background(), not r.Context(), which is cancelled the moment
// this handler returns.
//
// See specServiceFromDesired's own doc comment for the fidelity losses
// this reconstruction carries versus the original app.yaml.
func (rt *Router) handleTriggerBuild(w http.ResponseWriter, r *http.Request) {
	if rt.builder == nil {
		writeError(w, http.StatusNotImplemented, "manual build trigger is not configured on this control plane")
		return
	}

	name := r.PathValue("name")

	existing, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: trigger build: load app failed", err, slog.String("name", name))
		return
	}
	// Freeze is checked further down with the body's override; this is the approval gate.
	if rt.refuseIfProtectedEnvironment(w, r, name, hintBuildProtected) {
		return
	}

	if refuseBuildOnly(w, *existing) {
		return
	}

	var req triggerBuildRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	repoURL, err := rt.unmaskRepoURL(r.Context(), name, req.RepoURL)
	if err != nil {
		rt.internalError(w, "api: trigger build: resolve repo url failed", err, slog.String("name", name))
		return
	}
	req.RepoURL = repoURL
	if siteScopedRequest(r) {
		if msg := rt.siteTokenBuildProblem(r.Context(), name, existing.Image, req); msg != "" {
			writeError(w, http.StatusForbidden, msg)
			return
		}
	}
	if len(existing.BindMounts) > 0 && rt.refuseBindMountRun(w, r, existing.BindMounts, !rt.buildsStoredSource(r.Context(), name, req)) {
		return
	}
	finalRepo := req.ImageRepo
	if finalRepo == "" {
		finalRepo = rt.ownImageRepo(r.Context(), name, existing.Image)
	}
	if status, msg := rt.checkFinalImageRepo(r.Context(), name, finalRepo, true); status != 0 {
		writeError(w, status, msg)
		return
	}
	if status, msg := rt.validateRerunOf(r.Context(), name, req.RerunOf); status != 0 {
		writeError(w, status, msg)
		return
	}
	r = r.WithContext(withRerunOf(r.Context(), req.RerunOf))
	r, ok := rt.withDeployMessage(w, r, req.Message)
	if !ok {
		return
	}
	freezeNote, ok := rt.freezeGate(w, r, name, req.freezeOverride)
	if !ok {
		return
	}
	contractDone, ok := rt.envContractDeployGuard(w, r, existing, false)
	if !ok {
		return
	}

	if rt.refuseNodeCritical(r.Context(), w, *existing, existing.Image, store.DeployAttemptSourceManual) {
		return
	}

	buildType := req.Build.Type
	if buildType == "" {
		buildType = spec.BuildDockerfile
	}
	stagedURL, markLaunched := "", func() {}
	if req.SourceURL != "" {
		if buildType != spec.BuildStatic || req.UploadHash != "" {
			writeError(w, http.StatusBadRequest, "source_url needs build.type \"static\" and cannot be combined with upload_hash")
			return
		}
		if !rt.isPagesSiteApp(r.Context(), name, existing.Image) {
			writeError(w, http.StatusBadRequest, "source_url deploys only to a static site")
			return
		}
		hash, fresh, serr := rt.stagePagesSourceURL(r.Context(), name, req.SourceURL)
		if serr != nil {
			writeError(w, serr.status, serr.msg)
			return
		}
		req.UploadHash = hash
		launched := false
		defer func() {
			if fresh && !launched {
				rt.removeStagedPagesSource(name, hash)
			}
		}()
		stagedURL, markLaunched = req.SourceURL, func() { launched = true }
	}
	switch buildType {
	case spec.BuildDockerfile, spec.BuildRailpack, spec.BuildStatic, spec.BuildImage:
		// Supported: internal/deploy.Pipeline.Deploy has a real case for
		// each of these four.
	case spec.BuildCompose:
		// Fails before any git I/O: a manual build trigger rebuilds one
		// already-existing single service, but a compose file always
		// declares its own set of services, which can only ever be
		// expanded into a real multi-service deploy (POST
		// /api/v1/apps/{name}/deploy-spec, internal/deploy.Pipeline.
		// DeploySpec's own expandComposeServices), never a single one, so
		// there's nothing worth cloning first to find out.
		writeError(w, http.StatusBadRequest, fmt.Sprintf("build.type %q is only supported via a multi-service deploy (POST /api/v1/apps/{name}/deploy-spec), not a manual build trigger", buildType))
		return
	default:
		writeError(w, http.StatusBadRequest, fmt.Sprintf("build.type %q is not recognized", buildType))
		return
	}

	var upload sourceupload.Meta
	if req.UploadHash != "" {
		var status int
		var msg string
		if upload, status, msg = rt.prepareUploadBuild(name, &req, buildType); status != 0 {
			writeError(w, status, msg)
			return
		}
	}

	var gitNote string
	var gitHook *pushWebhookStatus
	var inline inlineMeta
	if req.InlineSource != nil {
		var status int
		var msg string
		if inline, status, msg = rt.prepareInlineBuild(r, name, &req, buildType); status != 0 {
			writeError(w, status, msg)
			return
		}
	}

	if buildType == spec.BuildImage {
		if req.Build.Image == "" {
			writeError(w, http.StatusBadRequest, "build.image is required for build.type \"image\"")
			return
		}
		if req.Build.BaseDirectory != "" {
			writeError(w, http.StatusBadRequest, "build.base_directory is not meaningful for build.type \"image\"")
			return
		}
		if req.FromCache {
			writeError(w, http.StatusBadRequest, "from_cache needs a git source, not build.type \"image\"")
			return
		}
	} else if req.UploadHash == "" && inline.hash == "" {
		if req.RepoURL == "" {
			writeError(w, http.StatusBadRequest, "repo_url is required")
			return
		}
		if req.Ref != "" {
			gitNote, gitHook = rt.ensureBuildGitSource(r, name, req, buildType)
		}
		if gitsshkey.IsSSHURL(req.RepoURL) {
			if msg := rt.sshTriggerRefusal(r.Context(), name, req.RepoURL); msg != "" {
				writeError(w, http.StatusBadRequest, msg)
				return
			}
		} else if err := requireHTTPOrHTTPSScheme(req.RepoURL); err != nil {
			writeError(w, http.StatusBadRequest, "repo_url must use http or https")
			return
		}
		if req.Ref == "" {
			writeError(w, http.StatusBadRequest, "ref is required")
			return
		}
		if allowed, err := rt.triggerRepoAllowed(r.Context(), name, req.RepoURL); err != nil {
			rt.internalError(w, "api: trigger build: check repository failed", err, slog.String("name", name))
			return
		} else if !allowed {
			writeError(w, http.StatusForbidden, "repo_url must match the app's connected git source")
			return
		}
		if req.FromCache && !rt.callerHasAbility(r, AbilityReadSensitive) {
			writeError(w, http.StatusForbidden, "from_cache needs read access to sensitive data")
			return
		}
	}
	if req.NoCache && buildType != spec.BuildDockerfile {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("no_cache is only supported for build.type \"dockerfile\", not %q", buildType))
		return
	}
	if buildType == spec.BuildRailpack && req.Build.Path != "" {
		// See triggerBuildBuildInput.Path's own doc comment: railpack has
		// no path concept at all, so a caller-supplied one here is a
		// mistake worth failing loudly on, not a value that would
		// otherwise be silently discarded by deployRailpack.
		writeError(w, http.StatusBadRequest, "build.path is not meaningful for build.type \"railpack\"")
		return
	}
	if buildType != spec.BuildDockerfile && len(req.Build.Args) > 0 {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("build.args is not meaningful for build.type %q", buildType))
		return
	}

	// AbilityDeploy alone (this route's own gate) is not enough to
	// authorize minting a live GitHub App installation token: repoURL is
	// fully caller-controlled, so an unscoped mint would let any
	// deploy-only caller read any private repo the org's installation can
	// reach. Checked once, in request scope, before the goroutine outlives r.
	allowPrivateRepoAuth := rt.callerHasAbility(r, AbilityReadSensitive) && gitHubAppTokenAllowed(r.Context())

	buildReq := rt.manualBuildRequestFor(r.Context(), name, *existing, req, buildType)
	if err := rt.applyStoredStaticSettings(r.Context(), name, req, buildType, &buildReq); err != nil {
		rt.internalError(w, "api: trigger build: load git source failed", err, slog.String("name", name))
		return
	}
	rt.applyAppBuildSettings(r.Context(), name, &buildReq)
	buildReq.ProxyAuthorizer = rt.proxyAuthorizerFor(r, name)
	source := store.DeployAttemptSourceManual
	attemptCtx := r.Context()
	if req.UploadHash != "" {
		source = store.DeployAttemptSourceUpload
		attemptCtx = withUploadCommitMeta(attemptCtx, upload)
	}
	if inline.hash != "" {
		source = store.DeployAttemptSourceUpload
		attemptCtx = withInlineCommitMeta(attemptCtx, inline)
	}

	// A queued build cannot carry a released hold's guard, so it is checked before it can be queued.
	if err := store.CheckWriteGuard(r.Context()); err != nil {
		rt.internalError(w, "api: trigger build: not run", err, slog.String("name", name))
		return
	}

	// Uploads and inline files expire on their own schedule, so only a source that can be fetched again may wait.
	if req.UploadHash == "" && inline.hash == "" {
		resp, handled := rt.holdBuildForNode(w, r, *existing, req, buildReq, freezeNote, allowPrivateRepoAuth)
		if handled {
			if resp != nil {
				resp.GitSourceNote, resp.Webhook = gitNote, gitHook
				writeJSON(w, http.StatusAccepted, *resp)
			}
			return
		}
	}

	rt.buildStartMu.Lock()
	if rt.deploySafety != nil {
		if rt.buildsHeld(r.Context()) || rt.deployBlocker(r.Context(), name) {
			resp, err := rt.enqueueManualBuild(attemptCtx, *existing, req, buildReq, freezeNote, allowPrivateRepoAuth)
			rt.buildStartMu.Unlock()
			if err != nil {
				rt.internalError(w, "api: trigger build: queue failed", err, slog.String("name", name))
				return
			}
			markLaunched()
			rt.auditInlineSource(r, name, inline)
			rt.auditPagesURLDeploy(r, name, stagedURL)
			resp.GitSourceNote, resp.Webhook = gitNote, gitHook
			resp.Warning = rt.recordDeployMessage(r.Context(), name, resp.ID)
			contractDone()
			writeJSON(w, http.StatusAccepted, resp)
			return
		}
	} else if rt.hasRunningDeployAttempt(r.Context(), name) {
		rt.buildStartMu.Unlock()
		writeError(w, http.StatusConflict, "a deploy for this app is already running")
		return
	}
	run := rt.beginManualBuild(attemptCtx, *existing, buildReq, buildType, source, req.DetectedFramework, freezeNote, allowPrivateRepoAuth)
	rt.buildStartMu.Unlock()

	run.repoURL, run.ref, run.fromCache = req.RepoURL, req.Ref, req.FromCache
	run.guard = store.CarryWriteGuard(r.Context())
	go rt.runManualBuild(run) //nolint:gosec // the build outlives the request; runManualBuild derives its own context

	markLaunched()
	rt.auditInlineSource(r, name, inline)
	rt.auditPagesURLDeploy(r, name, stagedURL)
	contractDone()
	writeJSON(w, http.StatusAccepted, triggerBuildResponse{ID: run.id, GitSourceNote: gitNote, Webhook: gitHook, Warning: rt.recordDeployMessage(r.Context(), name, run.id)})
}

// specServiceFromDesired reconstructs the parts of a spec.Service that
// store.DesiredService can represent, so a manual build's
// internal/deploy.Pipeline call has a full spec.Service to build
// against, the same input shape internal/webhook already gives it from a
// parsed app.yaml. buildCfg is passed straight through as the
// reconstructed Service's Build block, since store.DesiredService has no
// build.type/build.path column at all: confirmed via internal/store (no
// RepoURL/GitRef/Build fields anywhere in service.go) and
// internal/api/router.go's own package doc comment ("Deploy trigger... doesn't
// build anything"). This reverses internal/deploy's own toDesiredService
// (internal/deploy/translate.go), field for field, wherever a reverse is
// possible.
//
// One known, deliberate fidelity loss versus the original app.yaml:
//
//   - { from: ... } cross-resource references can never be reconstructed:
//     store.DesiredService.Env only ever holds already-resolved literal
//     values (internal/deploy's own literalEnv), so a service that
//     originally declared { from: postgres.main.url } has no trace of
//     that left to rebuild. Not a new gap this endpoint introduces: the
//     same already-resolved-only shape already applies to every other
//     reader of DesiredService in this codebase (e.g. GET
//     /api/v1/apps/{name}).
func specServiceFromDesired(svc store.DesiredService, buildCfg spec.Build) spec.Service {
	out := spec.Service{
		Build:   buildCfg,
		Domains: svc.Domains,
		Port:    svc.Port,
		Labels:  svc.Labels,
	}
	if len(svc.Env) > 0 || len(svc.SecretEnv) > 0 || len(svc.VaultEnv) > 0 {
		out.Env = make(map[string]spec.EnvVar, len(svc.Env)+len(svc.SecretEnv)+len(svc.VaultEnv))
		// Ids Levelrail generated last deploy are dropped so this deploy mints fresh ones.
		for k, v := range deploy.StripGeneratedEnv(svc.Env) {
			out.Env[k] = spec.EnvVar{Value: v}
		}
		// Required carries through from store.DesiredService.SecretEnv
		// (SecretEnvRef.Required), not just the name: a required-but-unset
		// secret must reject this build the same way it already rejects a
		// fresh app.yaml-driven deploy (internal/deploy.Pipeline.
		// validateEnv), see SecretEnvRef's own doc comment for why this
		// used to be lossy here.
		for _, ref := range svc.SecretEnv {
			out.Env[ref.Name] = spec.EnvVar{Secret: true, Required: ref.Required}
		}
		// VaultEnv reconstructs exactly, unlike SecretEnv above: it stores
		// the full { path, key } reference, not just a name, so there is
		// no fidelity loss to call out here.
		for k, ref := range svc.VaultEnv {
			if ref.Conn != "" {
				out.Env[k] = spec.EnvVar{SecretRef: &spec.SecretRef{Conn: ref.Conn, Path: ref.Path, Key: ref.Key, Version: ref.Version}}
				continue
			}
			out.Env[k] = spec.EnvVar{Vault: &spec.VaultRef{Path: ref.Path, Key: ref.Key}}
		}
	}
	// A rebuild must keep the app's scale and database links, not reset them to defaults.
	out.Replicas = svc.Replicas
	for k, ref := range svc.DatabaseEnv {
		if out.Env == nil {
			out.Env = map[string]spec.EnvVar{}
		}
		out.Env[k] = spec.EnvVar{From: ref.Database + "." + ref.Field}
	}
	if svc.Resources != nil {
		out.Resources = specResourcesFromStore(*svc.Resources)
	}
	if svc.Resources != nil && svc.Resources.ReadOnlyRootfs != nil {
		on := *svc.Resources.ReadOnlyRootfs
		out.Security = &spec.Security{ReadOnlyRootfs: &on}
	}
	if svc.Health != nil {
		out.Health = specHealthFromStore(*svc.Health)
		out.Restart = svc.Health.Restart
	}
	if svc.Egress != nil {
		out.Egress = specEgressFromStore(*svc.Egress)
	}
	out.Tolerations, out.Affinity = placement.DecodeRules(svc.Tolerations, svc.Affinity)
	if len(svc.InternalDNSNames) > 0 {
		out.DNS = &spec.DNS{Names: svc.InternalDNSNames}
	}
	return out.WithNextCache(svc.NextCache).WithNextImageCache(svc.NextImageCache)
}

// specEgressFromStore reverses internal/deploy's own toServiceEgressPolicy
// exactly: unlike SecretEnv above, ServiceEgressPolicy stores every field
// an app.yaml egress: block can express, so there's no fidelity loss to
// call out here either. Without this, a build-triggered redeploy
// (specServiceFromDesired's own caller) would silently wipe out an
// already-configured egress policy the next time it runs
// toDesiredService/SaveDesiredService, since that call replaces the
// whole record.
func specEgressFromStore(e store.ServiceEgressPolicy) *spec.Egress {
	allow := make([]spec.EgressAllow, len(e.Allow))
	for i, a := range e.Allow {
		allow[i] = spec.EgressAllow{Host: a.Host, Port: a.Port, PortEnd: a.PortEnd}
	}
	return &spec.Egress{Mode: e.Mode, Allow: allow}
}

func specResourcesFromStore(r store.ServiceResources) *spec.Resources {
	out := &spec.Resources{}
	if r.MemoryBytes > 0 {
		out.Memory = formatMemoryBytes(r.MemoryBytes)
	}
	if r.NanoCPUs > 0 {
		out.CPU = float64(r.NanoCPUs) / 1e9
	}
	if r.SwapMemoryBytes > 0 {
		out.SwapMemory = formatMemoryBytes(r.SwapMemoryBytes)
	}
	out.CPUSet = r.CPUSetCPUs
	if r.GPU != nil {
		out.GPU = &spec.GPU{Count: r.GPU.Count, Devices: r.GPU.DeviceIDs}
	}
	return out
}

// formatMemoryBytes reverses internal/deploy's own parseMemoryBytes
// (internal/deploy/translate.go), which only ever accepts app.yaml's
// "512Mi"/"1Gi" shape. Prefers Gi when bytes divides evenly into it,
// matching how an operator would most naturally have written a large
// limit by hand; falls back to Mi via integer division otherwise, which
// is exact for every value this codebase's own UI can ever have produced
// (web/src/components/ResourceLimitsEditor.tsx's own comment: "a
// whole-number MiB field... chosen specifically to keep the byte
// round-trip lossless"), and only lossy for a byte count nothing in this
// codebase's UI can actually create (e.g. one written directly through
// PUT /api/v1/apps/{name} by hand).
func formatMemoryBytes(bytes int64) string {
	const mi = 1024 * 1024
	const gi = mi * 1024
	if bytes%gi == 0 {
		return fmt.Sprintf("%dGi", bytes/gi)
	}
	return fmt.Sprintf("%dMi", bytes/mi)
}

func specHealthFromStore(h store.ServiceHealth) *spec.Health {
	out := &spec.Health{}
	if h.Readiness != nil {
		p := specProbeFromStore(*h.Readiness)
		out.Readiness = &p
	}
	if h.Liveness != nil {
		p := specProbeFromStore(*h.Liveness)
		out.Liveness = &p
	}
	if h.ReadyTimeout > 0 {
		out.ReadyTimeout = h.ReadyTimeout.String()
	}
	return out
}

// specProbeFromStore reverses internal/deploy's toServiceProbe.
func specProbeFromStore(p store.ServiceProbe) spec.Probe {
	out := spec.Probe{
		Port:            p.Port,
		Path:            p.Path,
		Scheme:          p.Scheme,
		Host:            p.Host,
		Headers:         p.Headers,
		TLSSkipVerify:   p.TLSSkipVerify,
		FollowRedirects: p.FollowRedirects,
		ExpectedStatus:  spec.StatusCodes(p.ExpectedStatus),
		Exec:            spec.ExecCommand(p.Exec),
		Failures:        p.Failures,
	}
	if p.Interval > 0 {
		out.Interval = p.Interval.String()
	}
	if p.Timeout > 0 {
		out.Timeout = p.Timeout.String()
	}
	return out
}

// hasRunningDeployAttempt gates a new deploy of name. A failed read counts as
// running, so two deploys never overlap; use runningDeployAttempt to show the state.
func (rt *Router) hasRunningDeployAttempt(ctx context.Context, name string) bool {
	running, err := rt.runningDeployAttempt(ctx, name)
	if err != nil {
		rt.logger.Error("api: running deploy check failed", slog.String("error", err.Error()), slog.String("name", name))
		return true
	}
	return running
}

// runningDeployAttempt reports whether name has a deploy attempt in flight.
func (rt *Router) runningDeployAttempt(ctx context.Context, name string) (bool, error) {
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, name)
	if err != nil {
		return false, fmt.Errorf("list deploy attempts: %w", err)
	}
	return slices.ContainsFunc(attempts, func(a store.DeployAttempt) bool {
		return a.Status == store.DeployAttemptStatusRunning
	}), nil
}
