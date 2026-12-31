package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"gopkg.in/yaml.v3"

	"github.com/glincker/levelrail/internal/gitsshkey"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/sourcecache"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/webhook"
)

// errGitSourceKindConflict keeps a compose source and a single-service source off one app.
var errGitSourceKindConflict = errors.New("this app already has a git source of the other kind (compose or single service); disconnect it first")

const defaultComposeRepoPath = "compose.yaml"

// maxComposeRepoPathBytes bounds a stored path; it is a format limit, not a tunable.
const maxComposeRepoPathBytes = 512

type setComposeSourceRequest struct {
	RepoURL     string `json:"repo_url"`
	Branch      string `json:"branch,omitempty"`
	ComposePath string `json:"compose_path,omitempty"`
	Token       string `json:"token,omitempty"`
	TriggerMode string `json:"trigger_mode,omitempty"`
}

// validateComposeRepoPath accepts only a clean repo-relative .yml or .yaml path.
func validateComposeRepoPath(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return defaultComposeRepoPath, nil
	}
	if len(p) > maxComposeRepoPathBytes {
		return "", fmt.Errorf("compose_path must be at most %d bytes", maxComposeRepoPathBytes)
	}
	for _, c := range p {
		if unicode.IsControl(c) || unicode.Is(unicode.Cf, c) {
			return "", errors.New("compose_path must not contain control or format characters")
		}
	}
	if strings.ContainsAny(p, "\\\x00") || strings.HasPrefix(p, "/") || filepath.IsAbs(p) {
		return "", errors.New("compose_path must be a path relative to the repository root")
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return "", errors.New("compose_path must stay inside the repository (no ..)")
		}
	}
	clean := path.Clean(p)
	if clean == "." {
		return "", errors.New("compose_path must name a file")
	}
	if ext := path.Ext(clean); ext != ".yml" && ext != ".yaml" {
		return "", errors.New("compose_path must end in .yml or .yaml")
	}
	return clean, nil
}

// readRepoComposeFile reads rel through os.Root, so a symlink cannot leave the checkout.
func (rt *Router) readRepoComposeFile(ctx context.Context, dir, rel string) ([]byte, error) {
	clean, err := validateComposeRepoPath(rel)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open checkout: %w", err)
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(filepath.FromSlash(clean))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("compose file %s not found in the repository", clean)
		}
		return nil, fmt.Errorf("compose file %s cannot be read inside the repository", clean)
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return nil, fmt.Errorf("compose file %s is not a regular file", clean)
	}
	limit := int64(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyComposeRepoFileMaxBytes))
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read compose file: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("compose file %s is larger than %d bytes", clean, limit)
	}
	return data, nil
}

// checkRepoComposeRefs refuses keys that would pull in other compose files, which are never resolved.
func checkRepoComposeRefs(body []byte) error {
	var doc map[string]any
	if err := yaml.Unmarshal(body, &doc); err != nil {
		return nil //nolint:nilerr // the compose parser reports the syntax error with its own message
	}
	if _, ok := doc["include"]; ok {
		return errors.New("include: is not supported for a compose file from git; inline the included services")
	}
	services, _ := doc["services"].(map[string]any)
	for name, raw := range services {
		svc, _ := raw.(map[string]any)
		if ext, ok := svc["extends"].(map[string]any); ok {
			if _, other := ext["file"]; other {
				return fmt.Errorf("service %q: extends: from another file is not supported; inline the keys", name)
			}
		}
	}
	return nil
}

// fetchRepoCompose checks out ref, builds what its compose file builds and returns
// the file ready to deploy without the checkout. Submodules and LFS stay off.
func (rt *Router) fetchRepoCompose(ctx context.Context, name string, gs store.GitSource, ref string) (repoComposeResult, int, string) {
	res, _, status, msg := rt.fetchRepoComposeMeta(ctx, name, gs, ref)
	return res, status, msg
}

// checkoutCommitOrder reads sha's first parent and commit time from the checkout, so a
// deploy-now cursor can refuse an older late push; zero values when it is not a repository.
func checkoutCommitOrder(dir, sha string) (before string, at time.Time) {
	repo, err := git.PlainOpenWithOptions(dir, &git.PlainOpenOptions{DetectDotGit: false})
	if err != nil {
		return "", time.Time{}
	}
	c, err := repo.CommitObject(plumbing.NewHash(sha))
	if err != nil {
		return "", time.Time{}
	}
	if len(c.ParentHashes) > 0 {
		before = c.ParentHashes[0].String()
	}
	return before, c.Committer.When
}

func (rt *Router) fetchRepoComposeMeta(ctx context.Context, name string, gs store.GitSource, ref string) (repoComposeResult, store.DeployOrder, int, string) {
	var none repoComposeResult
	order := store.DeployOrder{Automatic: true, CommitSHA: ref}
	if rt.gitSourceFetch == nil {
		return none, order, http.StatusNotImplemented, "git deploys are not configured on this control plane"
	}
	fetchCtx, token := sourcecache.WithOffline(ctx), ""
	// A pushed commit is already on this server, so the connected host's credential stays out of it.
	if gs.RepoURL != gitPushMirrorURL(name) {
		deployToken, scope, err := rt.deployCredentialAt(ctx, name, gs.RepoURL)
		if errors.Is(err, errGitSourceMoved) {
			return none, order, http.StatusConflict, err.Error()
		}
		if err != nil {
			rt.logger.Error("api: compose git source: resolve deploy token failed", slog.String("error", err.Error()), slog.String("name", name))
			return none, order, http.StatusInternalServerError, "internal error"
		}
		fetchCtx, token = sourcecache.WithScope(ctx, scope), deployToken
	}
	dir, cleanup, err := rt.gitSourceFetch(withCommitSigningApp(fetchCtx, name), gs.RepoURL, ref, token)
	if err != nil {
		rt.logger.Error("api: compose git source: fetch failed", slog.String("error", err.Error()), slog.String("name", name), slog.String("ref", ref))
		if errors.Is(err, errGitCommitNotFound) {
			return none, order, http.StatusUnprocessableEntity, "commit not found"
		}
		if errors.Is(err, sourcecache.ErrHostUnreachable) {
			return none, order, http.StatusServiceUnavailable, sourcecache.ErrHostUnreachable.Error()
		}
		return none, order, http.StatusInternalServerError, "deploy failed"
	}
	defer cleanup()
	order.Before, order.CommitAt = checkoutCommitOrder(dir, ref)
	body, err := rt.readRepoComposeFile(ctx, dir, gs.ComposePath)
	if err != nil {
		return none, order, http.StatusUnprocessableEntity, err.Error()
	}
	if err := checkRepoComposeRefs(body); err != nil {
		return none, order, http.StatusUnprocessableEntity, err.Error()
	}
	profiles, err := rt.repoDeployProfiles(ctx, name)
	if err != nil {
		rt.logger.Error("api: compose git source: load profiles failed", slog.String("error", err.Error()), slog.String("name", name))
		return none, order, http.StatusInternalServerError, "the app's compose profiles could not be read"
	}
	res, status, msg := rt.resolveRepoCompose(ctx, name, gs, dir, ref, body, profiles)
	return res, order, status, msg
}

// composeMembers returns a compose app's members, or ErrServiceNotFound when name is not one.
func (rt *Router) composeMembers(ctx context.Context, appID string) ([]store.DesiredService, error) {
	if rt.appGroups == nil {
		return nil, store.ErrServiceNotFound
	}
	members, err := rt.appGroups.ListServicesByApp(ctx, appID)
	if err != nil {
		return nil, err
	}
	if len(members) == 0 || members[0].Name == appID {
		return nil, store.ErrServiceNotFound
	}
	return members, nil
}

// stackNameTaken reports whether name is an app without a service row of its own: a compose app, a
// group that only holds static sites, or a branch deploy.
func (rt *Router) stackNameTaken(ctx context.Context, name string) (bool, error) {
	if taken, err := rt.composeStackExists(ctx, name); err != nil || taken {
		return taken, err
	}
	if taken, err := rt.branchDeployNameTaken(ctx, name); err != nil || taken {
		return taken, err
	}
	return rt.siteGroupTaken(ctx, name)
}

// branchDeployNameTaken reports whether a branch deploy or folder preview deploys as name, also while
// it is still building or failed: its removal deletes whatever runs under that name.
func (rt *Router) branchDeployNameTaken(ctx context.Context, name string) (bool, error) {
	if rt.branchDeploys == nil {
		return false, nil
	}
	return rt.branchDeploys.BranchDeployAppExists(ctx, name)
}

// composeStackExists reports whether name is a compose app or a reserved deleted one.
func (rt *Router) composeStackExists(ctx context.Context, name string) (bool, error) {
	if rt.deletedNameReserved(ctx, name) {
		return true, nil
	}
	_, err := rt.composeMembers(ctx, name)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, store.ErrServiceNotFound) {
		return false, nil
	}
	return false, err
}

// errAppNameTaken marks a name an app or a compose stack already holds.
var errAppNameTaken = errors.New("an app with this name already exists")

// appNameFree re-checks a new app name; callers hold lockAppName(name) so the
// check and the write cannot interleave with another create.
func (rt *Router) appNameFree(ctx context.Context, name string) error {
	if err := rt.appNameCheck(ctx, name); err != nil {
		return err
	}
	// A published site without an app row still belongs to whoever deployed it.
	if exists, err := rt.staticSiteExists(ctx, name); err != nil {
		return err
	} else if exists {
		return errAppNameTaken
	}
	// The caller holds the name lock, so values a deleted database or app left here are wiped before the new owner reads them.
	if err := rt.clearStaleSecretNamespace(ctx, name); err != nil {
		return err
	}
	return rt.clearStaleDeployHistory(ctx, name)
}

// deployNameFree is appNameFree for a name a running deploy writes: its history row may already
// exist, and redeploying its own static site is not a conflict.
func (rt *Router) deployNameFree(ctx context.Context, name string) error {
	// The deploy checked the group it joins with its own app name, see authorizeServiceNames.
	if err := rt.appNameCheck(withSiteGroupChecked(ctx, name), name); err != nil {
		return err
	}
	return rt.clearStaleSecretNamespace(ctx, name)
}

// appNameCheck is appNameFree without the secret wipe, for checks that run after a caller already wrote values.
func (rt *Router) appNameCheck(ctx context.Context, name string) error {
	if spec.IsReservedName(name) || previewShapedNameRefused(ctx, name) || rt.deletedNameReserved(ctx, name) {
		return errAppNameTaken
	}
	if store.IsCanaryService(name) {
		return errAppNameTaken
	}
	if _, err := rt.apps.GetDesiredService(ctx, name); err == nil {
		return errAppNameTaken
	} else if !errors.Is(err, store.ErrServiceNotFound) {
		return fmt.Errorf("check app %q: %w", name, err)
	}
	taken, err := rt.stackNameTaken(ctx, name)
	if err != nil {
		return fmt.Errorf("check stack %q: %w", name, err)
	}
	if taken {
		return errAppNameTaken
	}
	// Database credentials live under the bare database name, so an app must never share it.
	other, err := rt.nameTakenByOtherKind(ctx, name, store.NameKindApp, true)
	if err != nil {
		return fmt.Errorf("check name %q: %w", name, err)
	}
	if other {
		return errAppNameTaken
	}
	return nil
}

func (rt *Router) loadComposeGitSource(w http.ResponseWriter, r *http.Request, name string) (*store.GitSource, bool) {
	gs, err := rt.gitSources.GetGitSource(r.Context(), name)
	if errors.Is(err, store.ErrGitSourceNotFound) || (err == nil && gs.ComposePath == "") {
		writeError(w, http.StatusNotFound, "no compose git source connected for this app")
		return nil, false
	}
	if err != nil {
		rt.internalError(w, "api: compose git source: load failed", err, slog.String("name", name))
		return nil, false
	}
	return gs, true
}

// handleGetComposeSource handles GET /api/v1/apps/{name}/compose-source.
func (rt *Router) handleGetComposeSource(w http.ResponseWriter, r *http.Request) {
	if rt.gitSourceSecrets == nil {
		writeError(w, http.StatusNotImplemented, "git sources are not configured on this control plane (no master key set)")
		return
	}
	name := r.PathValue("name")
	gs, ok := rt.loadComposeGitSource(w, r, name)
	if !ok {
		return
	}
	hasToken, err := rt.gitSourceSecrets.Exists(r.Context(), store.GitSourceSecretsKey(name), gitSourceTokenKey)
	if err != nil {
		rt.internalError(w, "api: compose git source: check token failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, rt.gitSourceResourceFor(r.Context(), *gs, hasToken, name))
}

// handleSetComposeSource handles PUT /api/v1/apps/{name}/compose-source: deploy an
// existing compose app from a repo file. The webhook secret is shown once, on create.
func (rt *Router) handleSetComposeSource(w http.ResponseWriter, r *http.Request) {
	if rt.gitSourceSecrets == nil {
		writeError(w, http.StatusNotImplemented, "git sources are not configured on this control plane (no master key set)")
		return
	}
	name := r.PathValue("name")
	req, ok := decodeJSON[setComposeSourceRequest](w, r, maxDecodeBodyBytes)
	if !ok {
		return
	}
	prevPath := ""
	if prev, err := rt.gitSources.GetGitSource(r.Context(), name); err == nil {
		if prevPath = prev.ComposePath; prevPath == "" {
			writeError(w, http.StatusConflict, errGitSourceKindConflict.Error())
			return
		}
	} else if !errors.Is(err, store.ErrGitSourceNotFound) {
		rt.internalError(w, "api: compose git source: load existing failed", err, slog.String("name", name))
		return
	}
	if _, err := rt.composeMembers(r.Context(), name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "compose app not found: deploy the stack once, then connect its repository")
		return
	} else if err != nil {
		rt.internalError(w, "api: compose git source: list services failed", err, slog.String("name", name))
		return
	}
	if strings.TrimSpace(req.RepoURL) == "" {
		writeError(w, http.StatusBadRequest, "repo_url is required")
		return
	}
	repoURL, err := rt.unmaskRepoURL(r.Context(), name, req.RepoURL)
	if err != nil {
		rt.internalError(w, "api: compose git source failed", err, slog.String("name", name))
		return
	}
	req.RepoURL = repoURL
	if err := requireHTTPOrHTTPSScheme(req.RepoURL); err != nil && !gitsshkey.IsSSHURL(req.RepoURL) {
		writeError(w, http.StatusBadRequest, "repo_url must use http, https or ssh")
		return
	}
	composePath, err := validateComposeRepoPath(req.ComposePath)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	triggerMode, err := normalizeGitSourceTriggerMode(req.TriggerMode)
	if err != nil {
		writeError(w, http.StatusBadRequest, "trigger_mode for a compose source must be push or release: "+err.Error())
		return
	}
	branch := strings.TrimSpace(req.Branch)
	if branch == "" {
		branch = webhook.DefaultBranch
	}
	if msg := invalidBranchMessage(branch); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if composePath != prevPath {
		// Saved first, so a new path never exists without the person who chose it.
		if err := rt.noteComposePathChange(r, name); err != nil {
			rt.internalError(w, "api: compose git source: record path change failed", err, slog.String("name", name))
			return
		}
	}
	result, err := rt.connectGitSource(withRequestOrigin(r.Context(), r), name, connectGitSourceParams{
		RepoURL: req.RepoURL, Branch: branch, BuildType: spec.BuildCompose, Token: req.Token,
		TriggerMode: triggerMode, ComposePath: composePath,
	})
	if errors.Is(err, errGitSourceKindConflict) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		rt.internalError(w, "api: compose git source: connect failed", err, slog.String("name", name))
		return
	}
	status := http.StatusOK
	if result.Creating {
		status = http.StatusCreated
	}
	rt.logger.Info("api: compose git source connected", slog.String("name", name), slog.String("repo_url", redactURLCredentials(req.RepoURL)), slog.String("compose_path", composePath))
	writeJSON(w, status, result.Resource)
}

// composeDeployAccepted answers a deploy-now that runs in the background; the outcome is
// on the attempt in GET /api/v1/apps/{name}/deploy-attempts.
type composeDeployAccepted struct {
	AppID    string `json:"app_id"`
	DeployID string `json:"deploy_id"`
	Status   string `json:"status"`
}

// handleDeployComposeSource handles POST /api/v1/apps/{name}/compose-source/deploy:
// deploy the branch head as the caller, so the caller's own abilities gate it. It answers
// 202 once the attempt is recorded; ?wait=true holds the request and returns the result.
func (rt *Router) handleDeployComposeSource(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	gs, ok := rt.loadComposeGitSource(w, r, name)
	if !ok {
		return
	}
	if rt.refuseIfProtectedEnvironment(w, r, name, "push to the branch so the deploy goes through approval") {
		return
	}
	token, _, err := rt.resolveGitSourceDeployCredential(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: compose git source: resolve token failed", err, slog.String("name", name))
		return
	}
	sha, err := rt.resolveBranchSHA(rt.gitAuthCtx(r.Context(), name, gs.RepoURL), gs.RepoURL, gs.Branch, token)
	if err != nil {
		rt.logger.Warn("api: compose git source: resolve branch failed", slog.String("name", name), slog.String("error", err.Error()))
		writeError(w, http.StatusBadGateway, "could not resolve the branch head of the repository")
		return
	}
	if rt.shutdown.isDraining() {
		writeError(w, http.StatusServiceUnavailable, "the control plane is shutting down, retry shortly")
		return
	}
	attemptID, saved := rt.saveComposeAttempt(r.Context(), name, sha, store.DeployAttemptSourceManual)
	if !saved {
		rt.internalError(w, "api: compose git source: save attempt failed", errors.New("save attempt"), slog.String("name", name))
		return
	}
	d := composeHeadDeploy{name: name, sha: sha, attemptID: attemptID, gs: *gs, seq: composeHeadSeq.Add(1)}
	// Without an attempt row there is nothing to watch, so the request has to carry the result.
	if attemptID == "" || r.URL.Query().Get("wait") == "true" {
		defer rt.ownAttempt(attemptID)()
		mu := composeGitLock(name)
		mu.Lock()
		defer mu.Unlock()
		rt.runComposeHeadDeploy(w, r, d)
		return
	}
	rt.startComposeHeadDeploy(w, r, d)
	writeJSON(w, http.StatusAccepted, composeDeployAccepted{AppID: name, DeployID: attemptID, Status: store.DeployAttemptStatusRunning})
}
