package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strings"

	"github.com/glincker/levelrail/internal/appwizard"
	"github.com/glincker/levelrail/internal/dockerlint"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/repolayout"
	"github.com/glincker/levelrail/internal/store"
)

const analyzeBodyLimit = 16 << 10

// analyzeImportRequest is POST /api/v1/imports/analyze's body. Token is an
// optional one-shot deploy token for a private repository; it is used for
// this call only and never stored or logged.
type analyzeImportRequest struct {
	RepoURL       string `json:"repo_url"`
	Ref           string `json:"ref,omitempty"`
	BaseDirectory string `json:"base_directory,omitempty"`
	// Directory is an alias of BaseDirectory, used by the git-sources route.
	Directory      string `json:"directory,omitempty"`
	DockerfilePath string `json:"dockerfile_path,omitempty"`
	BuildType      string `json:"build_type,omitempty"`
	Name           string `json:"name,omitempty"`
	Token          string `json:"token,omitempty"`
}

// Reads a bounded set of files through the provider API, never a host clone, and returns suggestions with evidence.
// Creates nothing.
func (rt *Router) handleAnalyzeImport(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[analyzeImportRequest](w, r, analyzeBodyLimit)
	if !ok {
		return
	}
	req.RepoURL = strings.TrimSpace(req.RepoURL)
	if req.RepoURL == "" {
		writeError(w, http.StatusBadRequest, "repo_url is required")
		return
	}
	pinnedURL, pinnedRef, pinnedDir := normalizePastedRepoURL(req.RepoURL)
	req.RepoURL = pinnedURL
	if req.Ref == "" {
		req.Ref = pinnedRef
	}
	if req.BaseDirectory == "" && req.Directory == "" {
		req.BaseDirectory = pinnedDir
	}
	if err := requireHTTPOrHTTPSScheme(req.RepoURL); err != nil {
		writeError(w, http.StatusBadRequest, "repo_url must be a public http or https git URL")
		return
	}
	ctx := r.Context()
	token := req.Token
	if token == "" {
		token = rt.analysisToken(r, req.RepoURL)
	}
	open := rt.repoLayoutSource
	if open == nil {
		open = apiOnlyRepoLayoutSource
	}
	hosts := rt.repoLayoutHosts(ctx)

	branches := []string{strings.TrimSpace(req.Ref)}
	if branches[0] == "" {
		branches = rt.analyzeBranchCandidates(ctx, open, req.RepoURL, token, hosts)
	}
	if req.BaseDirectory == "" {
		req.BaseDirectory = strings.Trim(req.Directory, "/ ")
	}
	base := rt.appsBaseDomain(ctx)
	var lastErr error
	for _, branch := range branches {
		src, err := open(ctx, req.RepoURL, branch, token, hosts)
		if err != nil {
			lastErr = err
			break
		}
		res, err := appwizard.Analyze(ctx, src, appwizard.Options{
			RepoURL: req.RepoURL, Branch: branch, BaseDirectory: req.BaseDirectory, DockerfilePath: req.DockerfilePath,
			BuildType: req.BuildType, Name: req.Name, AppsBaseDomain: base, DomainFor: appBaseHost, DefaultVersion: defaultEngineVersion,
		})
		if err == nil {
			writeJSON(w, http.StatusOK, analyzeImportResponse{Analysis: res, DockerfileFindings: lintAnalyzedDockerfile(ctx, src, res, rt.dockerLintOptions(ctx))})
			return
		}
		lastErr = err
		var se *repolayout.StatusError
		if !errors.As(err, &se) || se.Status != http.StatusNotFound {
			break
		}
	}
	if errors.Is(lastErr, repolayout.ErrUnsupportedHost) {
		writeError(w, http.StatusUnprocessableEntity, "this host has no supported file API; use GitHub, GitLab, Bitbucket, Azure DevOps, Gitea or Forgejo, or connect your self-hosted provider, or import a compose file or image instead")
		return
	}
	rt.writeDetectError(w, "", req.RepoURL, lastErr)
}

type analyzeImportResponse struct {
	*appwizard.Analysis
	DockerfileFindings []dockerlint.Finding `json:"dockerfile_findings,omitempty"`
}

// lintAnalyzedDockerfile is advice before the first build, so a failed read reports nothing.
func lintAnalyzedDockerfile(ctx context.Context, src repolayout.Source, a *appwizard.Analysis, opts dockerlint.Options) []dockerlint.Finding {
	if a.Build.Type != "dockerfile" {
		return nil
	}
	name := a.Build.DockerfilePath
	if name == "" {
		name = path.Join(a.AppDirectory, "Dockerfile")
	}
	data, err := src.Read(ctx, name, maxDockerLintBody)
	if err != nil {
		return nil
	}
	_, ignoreErr := src.Read(ctx, path.Join(a.AppDirectory, ".dockerignore"), maxDockerLintBody)
	return dockerlint.Lint(string(data), ignoreErr == nil, opts).Findings
}

// analyzeBranchCandidates asks the provider for the default branch and keeps main then master
// only as the fallback for hosts that cannot answer.
func (rt *Router) analyzeBranchCandidates(ctx context.Context, open repoLayoutSourceFunc, repoURL, token string, hosts repolayout.Hosts) []string {
	fallback := []string{"main", "master"}
	probe, err := open(ctx, repoURL, "", token, hosts)
	if err != nil {
		return fallback
	}
	db, ok := probe.(repolayout.DefaultBrancher)
	if !ok {
		return fallback
	}
	branch, err := db.DefaultBranch(ctx)
	if err != nil || strings.TrimSpace(branch) == "" {
		return fallback
	}
	return []string{strings.TrimSpace(branch)}
}

// apiOnlyRepoLayoutSource never falls back to a clone: analysis reads only
// through a provider API, so untrusted code never reaches the host's disk.
func apiOnlyRepoLayoutSource(_ context.Context, repoURL, branch, token string, hosts repolayout.Hosts) (repolayout.Source, error) {
	return repolayout.NewAPISource(gitprovider.NewGuardedClient(), repoURL, branch, token, hosts)
}

func defaultEngineVersion(engine string) string {
	engines, err := store.SupportedDatabaseEngines()
	if err != nil {
		return ""
	}
	for _, e := range engines {
		if e.ID == engine {
			return e.DefaultVersion
		}
	}
	return ""
}

// analysisToken resolves a read credential for repoURL from the connected
// provider apps, or "" for a public repository. Connected accounts are instance
// credentials: a caller without read:sensitive, or scoped to a team, gets none.
func (rt *Router) analysisToken(r *http.Request, repoURL string) string {
	ctx := r.Context()
	if !rt.callerHasAbility(r, AbilityReadSensitive) || !gitHubAppTokenAllowed(ctx) {
		return ""
	}
	if t := rt.tokenForRepo(ctx, "", repoURL, true); t != "" {
		return t
	}
	if rt.gitConns == nil {
		return ""
	}
	for _, p := range []string{gitProviderGitLab, gitProviderGitea, gitProviderForgejo, gitProviderBitbucketServer} {
		if tok := rt.instanceAnalysisToken(ctx, p, repoURL); tok != "" {
			return tok
		}
	}
	return rt.cloudAnalysisToken(ctx, repoURL)
}

// cloudAnalysisToken covers Bitbucket Cloud and Azure DevOps, over https only.
// An Azure token is used only under its own organization's URL.
func (rt *Router) cloudAnalysisToken(ctx context.Context, repoURL string) string {
	u, err := url.Parse(repoURL)
	if err != nil || u.Scheme != "https" {
		return ""
	}
	if strings.EqualFold(u.Host, "bitbucket.org") {
		_, tok, err := rt.gitTokenForRepo(ctx, gitProviderBitbucket, repoURL, "")
		if err != nil {
			return ""
		}
		return tok
	}
	return rt.instanceAnalysisToken(ctx, gitProviderAzureDevOps, repoURL)
}

// instanceAnalysisToken uses a provider connection only for a repo under that
// connection's own scheme, host, port and path, the default connection first.
func (rt *Router) instanceAnalysisToken(ctx context.Context, provider, repoURL string) string {
	conns, err := rt.gitConns.ListGitConnections(ctx, provider)
	if err != nil {
		rt.logger.Warn("api: repo analysis: list git connections failed", slog.String("provider", provider), slog.String("error", err.Error()))
		return ""
	}
	match := ""
	for _, c := range conns {
		if repoUnderInstanceScheme(repoURL, c.InstanceURL) && (match == "" || c.IsDefault) {
			match = c.ID
		}
	}
	if match == "" {
		return ""
	}
	_, tok, err := rt.gitConnToken(ctx, match)
	if err != nil {
		return ""
	}
	return tok
}

// repoUnderInstanceScheme is repoUnderInstance that also accepts plain http
// when the operator saved the connection itself as http.
func repoUnderInstanceScheme(repoURL, instanceURL string) bool {
	repo, repoHTTP := strings.CutPrefix(repoURL, "http://")
	instance, instanceHTTP := strings.CutPrefix(instanceURL, "http://")
	if repoHTTP && instanceHTTP {
		return repoUnderInstance("https://"+repo, "https://"+instance)
	}
	return repoUnderInstance(repoURL, instanceURL)
}

// repoUnderInstance is repoOnConnectionInstance plus the instance's path, so
// one organization's token is not sent for another on the same host.
func repoUnderInstance(repoURL, instanceURL string) bool {
	if !repoOnConnectionInstance(repoURL, instanceURL) {
		return false
	}
	ru, rerr := url.Parse(repoURL)
	iu, ierr := url.Parse(instanceURL)
	if rerr != nil || ierr != nil || strings.Contains(ru.Path, "/../") {
		return false
	}
	return strings.HasPrefix(strings.ToLower(ru.Path), strings.ToLower(strings.TrimRight(iu.Path, "/"))+"/")
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Host)
}
