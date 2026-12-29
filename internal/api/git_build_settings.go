package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/go-git/go-git/v5/plumbing/transport"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"

	"github.com/glincker/levelrail/internal/defparse"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/repolayout"
	"github.com/glincker/levelrail/internal/sourcecache"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// repoLayoutSourceFunc opens a file-tree source for build detection. A seam
// so tests can serve a fake repository tree.
type repoLayoutSourceFunc func(ctx context.Context, repoURL, branch, token string, hosts repolayout.Hosts) (repolayout.Source, error)

func defaultRepoLayoutSource(ctx context.Context, repoURL, branch, token string, hosts repolayout.Hosts) (repolayout.Source, error) {
	src, err := repolayout.NewAPISource(gitprovider.NewGuardedClient(), repoURL, branch, token, hosts)
	if errors.Is(err, repolayout.ErrUnsupportedHost) {
		var auth transport.AuthMethod
		if token != "" {
			auth = &githttp.BasicAuth{Username: sourcecache.TokenUsername(repoURL), Password: token}
		}
		return repolayout.NewCloneSourceAuth(ctx, repoURL, branch, auth)
	}
	return src, err
}

// gitSourceResolvedBuild states, in repository-root-relative terms, what a
// deploy of the source builds.
type gitSourceResolvedBuild struct {
	ContextDir     string `json:"context_dir"`
	DockerfilePath string `json:"dockerfile_path,omitempty"`
	Summary        string `json:"summary"`
}

// resolveGitSourceBuild never fails: an invalid stored combination is
// reported through Summary so the dashboard can still render it.
func resolveGitSourceBuild(buildType, baseDirectory, buildPath, buildCommand, publishDir string) gitSourceResolvedBuild {
	base := strings.Trim(baseDirectory, "/")
	ctxDir := "."
	if base != "" {
		ctxDir = base
	}
	where := "the repository root"
	if base != "" {
		where = base
	}
	switch buildType {
	case spec.BuildDockerfile:
		df := buildPath
		if df == "" {
			df = path.Join(base, "Dockerfile")
		}
		return gitSourceResolvedBuild{ContextDir: ctxDir, DockerfilePath: df, Summary: fmt.Sprintf("Builds %s with %s as the build context.", df, where)}
	case spec.BuildStatic:
		if buildCommand != "" {
			return gitSourceResolvedBuild{ContextDir: ctxDir, Summary: fmt.Sprintf("Runs %q in %s, then serves %s as a static site.", buildCommand, where, path.Join(base, publishDir))}
		}
		return gitSourceResolvedBuild{ContextDir: ctxDir, DockerfilePath: buildPath, Summary: fmt.Sprintf("Serves a static site built from %s.", where)}
	default:
		return gitSourceResolvedBuild{ContextDir: ctxDir, Summary: fmt.Sprintf("Auto-detects the framework in %s.", where)}
	}
}

// validateGitSourceBuildPaths normalizes and validates a base directory and
// Dockerfile path pair. Both are relative to the repository root.
func validateGitSourceBuildPaths(buildType, baseDirectory, buildPath string) (base, p string, err error) {
	base, err = spec.NormalizeRepoPath("base_directory", baseDirectory)
	if err != nil {
		return "", "", err
	}
	p, err = spec.NormalizeRepoPath("build_path", buildPath)
	if err != nil {
		return "", "", err
	}
	if _, err := spec.ResolveGitBuild(buildType, base, p); err != nil {
		return "", "", err
	}
	return base, p, nil
}

// validateGitSourceStaticBuild checks the static build pair against the build
// type and Dockerfile/output path, with the same rules app.yaml gets.
func validateGitSourceStaticBuild(name, buildType, buildPath, command, publish string) error {
	return spec.ValidateStaticBuild(name, buildType, command, publish, buildPath, nil)
}

type setGitSourceBuildRequest struct {
	BuildType     string `json:"build_type"`
	BuildPath     string `json:"build_path"`
	BaseDirectory string `json:"base_directory"`
	BuildCommand  string `json:"build_command"`
	PublishDir    string `json:"publish_dir"`
	// StaticSPA nil keeps the current value; a static source only.
	StaticSPA *bool `json:"static_spa,omitempty"`
}

// handleSetGitSourceBuild handles PUT /api/v1/apps/{name}/git-source/build:
// replaces only the build type, Dockerfile path and base directory.
func (rt *Router) handleSetGitSourceBuild(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ctx := withRequestOrigin(r.Context(), r)

	var req setGitSourceBuildRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	buildType, err := normalizeGitSourceBuildType(req.BuildType)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	base, p, err := validateGitSourceBuildPaths(buildType, req.BaseDirectory, req.BuildPath)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateGitSourceStaticBuild(name, buildType, p, req.BuildCommand, req.PublishDir); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		writeError(w, http.StatusNotFound, "no git source connected for this app")
		return
	}
	if err != nil {
		rt.internalError(w, "api: set git source build: load failed", err, slog.String("name", name))
		return
	}
	if len(gs.Services) > 0 {
		writeError(w, http.StatusConflict, "this app deploys from a services map, edit the build settings in that map instead")
		return
	}
	if rt.refuseBindMountApps(w, r, name) {
		return
	}
	if err := rt.gitSources.SetGitSourceBuild(ctx, name, buildType, p, base, req.BuildCommand, req.PublishDir); err != nil {
		rt.internalError(w, "api: set git source build failed", err, slog.String("name", name))
		return
	}
	if req.StaticSPA != nil || buildType != spec.BuildStatic {
		on := req.StaticSPA != nil && *req.StaticSPA && buildType == spec.BuildStatic
		if err := rt.gitSources.SetGitSourceStaticSPA(ctx, name, on); err != nil {
			rt.internalError(w, "api: set git source spa failed", err, slog.String("name", name))
			return
		}
		gs.StaticSPA = on
	}
	gs.BuildType, gs.BuildPath, gs.BaseDirectory = buildType, p, base
	gs.BuildCommand, gs.PublishDir = req.BuildCommand, req.PublishDir
	hasToken := false
	if rt.gitSourceSecrets != nil {
		hasToken, err = rt.gitSourceSecrets.Exists(ctx, store.GitSourceSecretsKey(name), gitSourceTokenKey)
		if err != nil {
			rt.internalError(w, "api: set git source build: check token failed", err, slog.String("name", name))
			return
		}
	}
	rt.logger.Info("api: git source build settings updated", slog.String("name", name), slog.String("build_type", buildType), slog.String("base_directory", base), slog.String("build_path", p))
	writeJSON(w, http.StatusOK, rt.gitSourceResourceFor(ctx, *gs, hasToken, name))
}

type detectGitSourceRequest struct {
	Branch string `json:"branch,omitempty"`
}

type detectGitSourceResponse struct {
	Branch string `json:"branch"`
	repolayout.Result
	// NeedsBuildSettings is true when the source auto-detects the repository
	// root, there is no application at the root, and the repository has
	// Dockerfiles or workspace tooling: a build there would fail.
	NeedsBuildSettings bool `json:"needs_build_settings"`
}

// handleDetectGitSourceBuild handles POST /api/v1/apps/{name}/git-source/detect:
// lists candidate build roots from the provider's tree API, with no clone for
// GitHub, GitLab and Gitea.
func (rt *Router) handleDetectGitSourceBuild(w http.ResponseWriter, r *http.Request) {
	var req detectGitSourceRequest
	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	gs, branch, res, ok := rt.detectRepoLayout(w, r, r.PathValue("name"), req.Branch)
	if !ok {
		return
	}
	needs := gs.BuildType == spec.BuildRailpack && gs.BaseDirectory == "" && !res.RootHasApp &&
		(len(res.Dockerfiles) > 0 || res.LooksLikeMonorepo)
	writeJSON(w, http.StatusOK, detectGitSourceResponse{Branch: branch, Result: res, NeedsBuildSettings: needs})
}

// detectRepoLayout loads the app's git source and analyses its file tree. On
// failure it has already written the error response.
func (rt *Router) detectRepoLayout(w http.ResponseWriter, r *http.Request, name, reqBranch string) (*store.GitSource, string, repolayout.Result, bool) {
	ctx := r.Context()
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		writeError(w, http.StatusNotFound, "no git source connected for this app")
		return gs, "", repolayout.Result{}, false
	}
	if err != nil {
		rt.internalError(w, "api: detect git source build: load failed", err, slog.String("name", name))
		return gs, "", repolayout.Result{}, false
	}
	branch := strings.TrimSpace(reqBranch)
	if branch == "" {
		branch = gs.Branch
	}
	if err := requireHTTPOrHTTPSScheme(gs.RepoURL); err != nil {
		writeError(w, http.StatusBadRequest, "repo_url must use http or https")
		return gs, "", repolayout.Result{}, false
	}

	token := rt.tokenForRepo(ctx, name, gs.RepoURL, gitHubAppTokenAllowed(ctx))
	open := rt.repoLayoutSource
	if open == nil {
		open = defaultRepoLayoutSource
	}
	src, err := open(ctx, gs.RepoURL, branch, token, rt.repoLayoutHosts(ctx))
	if err != nil {
		rt.writeDetectError(w, name, gs.RepoURL, err)
		return gs, "", repolayout.Result{}, false
	}
	res, err := repolayout.Detect(ctx, src)
	if err != nil {
		rt.writeDetectError(w, name, gs.RepoURL, err)
		return gs, "", repolayout.Result{}, false
	}
	return gs, branch, res, true
}

func (rt *Router) writeDetectError(w http.ResponseWriter, name, repoURL string, err error) {
	var se *repolayout.StatusError
	switch {
	case errors.As(err, &se) && se.Status == http.StatusNotFound:
		writeError(w, http.StatusNotFound, "the repository or branch was not found, or the stored token cannot see it")
	case errors.As(err, &se) && (se.Status == http.StatusUnauthorized || se.Status == http.StatusForbidden):
		writeError(w, http.StatusUnprocessableEntity, "the provider refused access to this repository, check the deploy token or app installation")
	default:
		rt.logger.Error("api: detect git source build failed", slog.String("error", err.Error()), slog.String("name", name), slog.String("repo_url", redactURLCredentials(repoURL)))
		writeError(w, http.StatusBadGateway, "could not read the repository file tree")
	}
}

func (rt *Router) repoLayoutHosts(ctx context.Context) repolayout.Hosts {
	var hosts repolayout.Hosts
	if rt.githubApp != nil {
		if conn, err := rt.githubApp.GetGitHubAppConnection(ctx); err == nil {
			if u, perr := url.Parse(conn.InstanceURL); perr == nil {
				hosts.GitHub = u.Host
			}
		}
	}
	if rt.gitConns == nil {
		return hosts
	}
	conns, err := rt.gitConns.ListGitConnections(ctx, "")
	if err != nil {
		return hosts
	}
	for _, c := range conns {
		switch c.Provider {
		case gitProviderGitLab:
			hosts.GitLab = c.Host
		case gitProviderGitea, gitProviderForgejo:
			hosts.Gitea = c.Host
		case gitProviderBitbucketServer:
			hosts.BitbucketServer = c.Host
		case gitProviderAzureDevOps:
			// Cloud hosts are recognised already; only a self-hosted server needs naming.
			if !repolayout.IsAzureCloudHost(c.Host) {
				hosts.AzureDevOps = c.Host
			}
		}
	}
	return hosts
}

// definitionBuild is what a definition file in the checkout asks a git build to do.
type definitionBuild struct {
	// Dockerfile is relative to the repository root, empty when there is no usable file.
	Dockerfile string
	// Note explains why the file cannot drive a git build; empty when it can or is absent.
	Note string
}

// resolveDefinitionBuild reads the definition file under base through read
// (size-capped by the caller's limit) and keeps the Dockerfile inside the checkout.
func resolveDefinitionBuild(read func(p string, limit int) ([]byte, error), base string) definitionBuild {
	base = strings.Trim(base, "/")
	b, err := read(path.Join(base, defparse.FileName), defparse.MaxBytes+1)
	if err != nil || len(b) == 0 {
		return definitionBuild{}
	}
	def, err := defparse.Parse(b)
	if err != nil {
		return definitionBuild{Note: err.Error()}
	}
	switch {
	case def.ImageName != "":
		return definitionBuild{Note: defparse.FileName + " sets imageName, which git builds do not support; deploy a prebuilt image with the image source instead"}
	case len(def.DockerfileLines) > 0:
		return definitionBuild{Note: defparse.FileName + " sets dockerfileLines, which git builds do not support; commit a Dockerfile and set dockerfilePath"}
	case def.DockerfilePath == "":
		return definitionBuild{}
	}
	full := path.Join(base, def.DockerfilePath)
	if full == ".." || strings.HasPrefix(full, "../") || path.IsAbs(full) {
		return definitionBuild{Note: defparse.FileName + " dockerfilePath leaves the checkout"}
	}
	if _, err := read(full, 1); err != nil {
		return definitionBuild{Note: fmt.Sprintf("%s dockerfilePath %q is not a file in the repository", defparse.FileName, def.DockerfilePath)}
	}
	return definitionBuild{Dockerfile: full}
}
