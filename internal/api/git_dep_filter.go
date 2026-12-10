package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/repolayout"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/pathfilter"
)

const (
	codeDeployPaths  = "deploy_paths"
	codePathsIgnored = "paths_ignored"
)

// pushDecisionStore is the optional store surface for recorded push decisions.
type pushDecisionStore interface {
	SaveGitPushDecision(ctx context.Context, d store.GitPushDecision, keep int) error
	ListGitPushDecisions(ctx context.Context, serviceName string, limit int) ([]store.GitPushDecision, error)
}

type dependencyFilterSetter interface {
	SetGitSourceDependencyFilter(ctx context.Context, serviceName string, enabled bool) error
}

// pushVerdict decides one change. useGraph false applies only the path lists.
func pushVerdict(f pathfilter.Filter, useGraph bool, files []string, graph func([]string) repolayout.Verdict) repolayout.Verdict {
	// ref: e6b78a860d4e
	if len(files) == 0 {
		return repolayout.Verdict{Rebuild: true, Code: repolayout.CodeUnknown, Reason: "rebuild: the changed files are not known"}
	}
	if !useGraph {
		res := f.Apply(files)
		if res.Run {
			return repolayout.Verdict{Rebuild: true, Code: codeDeployPaths, Reason: "rebuild: the path filter lets this change through"}
		}
		return repolayout.Verdict{Code: codeDeployPaths, Reason: res.Reason}
	}
	ignore := pathfilter.Filter{Ignore: f.Ignore}
	var kept []string
	for _, file := range files {
		if ignore.Apply([]string{file}).Run {
			kept = append(kept, file)
		}
	}
	if len(kept) == 0 {
		return repolayout.Verdict{Code: codePathsIgnored, Reason: "skipped: every changed path matched paths_ignore"}
	}
	v := graph(kept)
	if !v.Rebuild && len(f.Paths) > 0 && (pathfilter.Filter{Paths: f.Paths}).Apply(kept).Run {
		return repolayout.Verdict{Rebuild: true, Code: codeDeployPaths, Reason: "rebuild: a changed file matches the deploy paths"}
	}
	return v
}

// serviceWatchFilters returns one filter per built service of a services map,
// or nil when any of them declares no watch paths and so deploys on every push.
func serviceWatchFilters(services map[string]spec.Service) []pathfilter.Filter {
	var out []pathfilter.Filter
	for _, svc := range services {
		if svc.Build.Type == spec.BuildImage {
			continue
		}
		f := pathfilter.Filter{Paths: svc.Build.WatchPaths, Ignore: svc.Build.WatchPathsIgnore}
		if f.IsZero() {
			return nil
		}
		out = append(out, f)
	}
	return out
}

// hasPushFilter reports whether any rule can skip a push for this source.
func hasPushFilter(gs store.GitSource) bool {
	return !deployPathFilter(gs).IsZero() || gs.DependencyFilter || serviceWatchFilters(gs.Services) != nil
}

// sourcePushVerdict decides one change. Deploy paths set on the source win
// over the app spec's watch paths.
func sourcePushVerdict(gs store.GitSource, files []string, graph func([]string) repolayout.Verdict) repolayout.Verdict {
	f := deployPathFilter(gs)
	watch := serviceWatchFilters(gs.Services)
	if !f.IsZero() || watch == nil || len(files) == 0 {
		return pushVerdict(f, gs.DependencyFilter, files, graph)
	}
	for _, w := range watch {
		if w.Apply(files).Run {
			return repolayout.Verdict{Rebuild: true, Code: codeDeployPaths, Reason: "rebuild: a changed file matches a service's watch paths"}
		}
	}
	return repolayout.Verdict{Code: codeDeployPaths, Reason: "skipped: no changed path matched any service's watch paths"}
}

// appPackageDir is the workspace directory a single service source builds.
func appPackageDir(gs store.GitSource) string {
	if gs.BaseDirectory != "" {
		return gs.BaseDirectory
	}
	if d := path.Dir(gs.BuildPath); d != "." {
		return d
	}
	return ""
}

// dependencyVerdict reads the workspace manifests at ref. Any failure rebuilds.
func (rt *Router) dependencyVerdict(ctx context.Context, name string, gs store.GitSource, ref string, allowApp bool, files []string) repolayout.Verdict {
	fail := func(reason string) repolayout.Verdict {
		return repolayout.Verdict{Rebuild: true, Code: repolayout.CodeUnknown, Reason: "rebuild: " + reason}
	}
	if len(gs.AdditionalServices) > 0 || len(gs.Services) > 0 || gs.ComposePath != "" {
		return fail("this source deploys several services")
	}
	if requireHTTPOrHTTPSScheme(gs.RepoURL) != nil {
		return fail("the repository cannot be listed over http")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyDepGraphTimeoutSeconds))*time.Second)
	defer cancel()
	open := rt.repoLayoutSource
	if open == nil {
		open = defaultRepoLayoutSource
	}
	src, err := open(ctx, gs.RepoURL, ref, rt.tokenForRepo(ctx, name, gs.RepoURL, allowApp), rt.repoLayoutHosts(ctx))
	if err == nil {
		var paths []string
		var truncated bool
		if paths, truncated, err = src.Paths(ctx); err == nil {
			read := func(p string, limit int) ([]byte, error) { return src.Read(ctx, p, limit) }
			lim := repolayout.GraphLimits{
				MaxMembers:    rt.runtimeSettings.Limit(ctx, runtimesettings.KeyDepGraphMaxMembers),
				MaxManifestKB: rt.runtimeSettings.Limit(ctx, runtimesettings.KeyDepGraphMaxManifestKB),
			}
			return repolayout.BuildGraph(paths, truncated, read, lim).Decide(appPackageDir(gs), files)
		}
	}
	rt.logger.Warn("api: dependency filter: repository unavailable", slog.String("name", name), slog.String("error", redactURLCredentials(err.Error())))
	return fail("the repository could not be read")
}

func (rt *Router) recordPushDecision(ctx context.Context, name, ref, sha string, v repolayout.Verdict) {
	if rt.logger != nil {
		rt.logger.Info("api: push decision", slog.String("name", name), slog.String("commit", sha), slog.Bool("rebuild", v.Rebuild), slog.String("code", v.Code), slog.String("reason", v.Reason))
	}
	s, ok := rt.gitSources.(pushDecisionStore)
	if !ok {
		return
	}
	d := store.GitPushDecision{ServiceName: name, CommitSHA: sha, Ref: truncatedRef(ref), Rebuild: v.Rebuild, Code: v.Code, Reason: v.Reason}
	if err := s.SaveGitPushDecision(context.WithoutCancel(ctx), d, rt.runtimeSettings.Limit(ctx, runtimesettings.KeyPushDecisionKeep)); err != nil {
		rt.logger.Warn("api: push decision save failed", slog.String("name", name), slog.String("error", err.Error()))
	}
}

type pushDecisionResource struct {
	CommitSHA string `json:"commit_sha"`
	Ref       string `json:"ref"`
	Rebuild   bool   `json:"rebuild"`
	Code      string `json:"code"`
	Reason    string `json:"reason"`
	CreatedAt string `json:"created_at"`
}

// handleListGitPushDecisions handles GET /api/v1/apps/{name}/git-source/decisions.
func (rt *Router) handleListGitPushDecisions(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	s, ok := rt.gitSources.(pushDecisionStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "push decisions are not available on this control plane")
		return
	}
	rows, err := s.ListGitPushDecisions(r.Context(), name, rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyPushDecisionKeep))
	if err != nil {
		rt.internalError(w, "api: list push decisions failed", err, slog.String("name", name))
		return
	}
	out := make([]pushDecisionResource, 0, len(rows))
	for _, d := range rows {
		out = append(out, pushDecisionResource{CommitSHA: d.CommitSHA, Ref: d.Ref, Rebuild: d.Rebuild, Code: d.Code, Reason: d.Reason, CreatedAt: d.CreatedAt})
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) saveDependencyFilter(w http.ResponseWriter, r *http.Request, name string, enabled bool) bool {
	setter, ok := rt.gitSources.(dependencyFilterSetter)
	if !ok {
		writeError(w, http.StatusNotImplemented, "dependency filtering is not available on this control plane")
		return false
	}
	if err := setter.SetGitSourceDependencyFilter(r.Context(), name, enabled); err != nil {
		rt.internalError(w, "api: set dependency filter failed", err, slog.String("name", name))
		return false
	}
	rt.auditGitSetting(r, name, AuditActionGitDependencyFilter, map[string]any{"app": name, "enabled": enabled})
	return true
}

// AuditActionGitDependencyFilter marks the audit row of a dependency filter toggle.
const AuditActionGitDependencyFilter = "git_source.dependency_filter"

func validCommitSHA(s string) error {
	if len(s) < 7 || len(s) > 64 || strings.Trim(s, "0123456789abcdefABCDEF") != "" {
		return fmt.Errorf("base and head must be commit SHAs")
	}
	return nil
}
