package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/gitprovider/reporef"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/safego"
	"github.com/glincker/levelrail/internal/sourcecache"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// manualBuildRequest turns a validated build trigger into the pipeline request.
func manualBuildRequest(name string, existing store.DesiredService, req triggerBuildRequest, buildType string) deploy.Request {
	imageRepo := req.ImageRepo
	if imageRepo == "" {
		imageRepo = defaultImageRepo(name, existing.Image)
	}
	buildCfg := spec.Build{Type: buildType, Path: req.Build.Path, BaseDirectory: req.Build.BaseDirectory, Args: req.Build.Args}
	if buildType == spec.BuildImage {
		buildCfg = spec.Build{Type: buildType, Image: req.Build.Image}
	}
	svc := specServiceFromDesired(existing, buildCfg)
	if buildType == spec.BuildStatic && req.Build.StaticSPA {
		svc.Static = &spec.StaticOptions{SPA: true}
	}
	return deploy.Request{
		ServiceName: name,
		Service:     svc,
		Stored:      &existing,
		CommitSHA:   req.Ref,
		ImageRepo:   imageRepo,
		NoCache:     req.NoCache,
	}
}

// Keeps a rebuild or push deploy in the repo the app's builds already use, so earlier tags stay rollback targets.
// Other images fall back to the app name.
func defaultImageRepo(name, current string) string {
	current, _, _ = strings.Cut(current, "@")
	i := strings.LastIndex(current, ":")
	if i <= strings.LastIndex(current, "/") {
		return name
	}
	tag := current[i+1:]
	if spec.IsPendingImage(current) || commitSHATag.MatchString(tag) {
		return current[:i]
	}
	return name
}

var commitSHATag = lazyre.New(`^[0-9a-f]{40}$`)

// manualBuildRun is one manual build ready to execute: its attempt row exists
// and the pipeline request is complete.
type manualBuildRun struct {
	name, id, buildType  string
	repoURL, ref         string
	buildReq             deploy.Request
	progress             func(build.ProgressEvent)
	finish               func(error)
	setCommit            func(context.Context, string)
	allowPrivateRepoAuth bool
	fromCache            bool
	framework            string
	// guard carries a released agent hold's write guard into the detached run.
	guard func(context.Context) context.Context
}

// beginManualBuild records the attempt row and wires cancellation into the
// pipeline request. The caller holds buildStartMu.
func (rt *Router) beginManualBuild(ctx context.Context, existing store.DesiredService, buildReq deploy.Request, buildType, source, framework, freezeNote string, allowPrivate bool) manualBuildRun {
	if source == store.DeployAttemptSourceManual && buildType != spec.BuildImage {
		ctx = withRefBranch(ctx, buildReq.CommitSHA)
	}
	id, progress, finish, setCommit := rt.beginBuildDeployAttempt(ctx, buildReq, existing, source, framework)
	buildReq.AttemptID = id
	if id != "" {
		buildReq.Commit = func() error { return rt.commitDeploy(ctx, id) }
	}
	if freezeNote != "" && id != "" && rt.deploySafety != nil {
		if err := rt.deploySafety.SetDeployAttemptReason(ctx, id, freezeNote); err != nil {
			rt.logger.Warn("api: record freeze override failed", slog.String("attempt_id", id), slog.String("error", err.Error()))
		}
	}
	return manualBuildRun{
		name: existing.Name, id: id, buildType: buildType, buildReq: buildReq,
		progress: progress, finish: finish, setCommit: setCommit, allowPrivateRepoAuth: allowPrivate, framework: framework,
	}
}

// runManualBuild fetches, builds and deploys m, then finishes its attempt.
func (rt *Router) runManualBuild(m manualBuildRun) {
	defer safego.RecoverThen("manual build", func() {
		// A panic after the attempt was finished must not overwrite its result.
		if a, err := rt.deployAttempts.GetDeployAttempt(context.Background(), m.id); err == nil && a.Status != store.DeployAttemptStatusRunning {
			return
		}
		m.finish(errors.New(panicRunMessage))
	})
	ctx := rt.cancels.Bind(context.Background(), m.id) //nolint:gosec // deliberately not the request context: it ends when the handler returns, which would abort the build
	buildReq, id, name := m.buildReq, m.id, m.name
	if m.guard != nil {
		ctx = m.guard(ctx)
	}
	// Queued, pushed and replayed builds reach here with no handler gate; block stops them before the fetch.
	if svc, gerr := rt.apps.GetDesiredService(ctx, name); gerr == nil {
		if cerr := rt.envContractBuildRefusal(ctx, svc, appEventActorSystem); cerr != nil {
			rt.emitStep(id, "detecting", "failed")
			m.finish(cerr)
			return
		}
	}
	buildReq.RefreshDesired = rt.keepStoredDomains
	var dep *forgeDeployment
	if m.buildType != spec.BuildImage {
		rt.emitStep(id, "detecting", "running")
		var sourceDir, commit string
		var cleanup func()
		var err error
		if strings.HasPrefix(m.repoURL, uploadURLPrefix) {
			sourceDir, commit, cleanup, err = rt.fetchUpload(ctx, name, m.repoURL)
		} else if strings.HasPrefix(m.repoURL, inlineURLPrefix) {
			sourceDir, commit, cleanup, err = rt.fetchInline(ctx, name, m.repoURL)
		} else {
			token, scope := rt.cloneCredential(ctx, name, m.repoURL, m.allowPrivateRepoAuth)
			fetchCtx := withCommitSigningApp(sourcecache.WithScope(ctx, scope), name)
			if m.fromCache {
				fetchCtx = sourcecache.WithOffline(fetchCtx)
			}
			sourceDir, commit, cleanup, err = rt.fetch(fetchCtx, m.repoURL, m.ref, token)
		}
		if err != nil {
			rt.logger.Error("api: trigger build: fetch source failed", slog.String("error", err.Error()), slog.String("name", name), slog.String("repo_url", redactURLCredentials(m.repoURL)), slog.String("ref", m.ref))
			rt.emitStep(id, "detecting", "failed")
			m.finish(err)
			return
		}
		defer cleanup()
		buildReq.SourceDir = sourceDir
		rt.ensureNextActionsKey(ctx, &buildReq, name, m.framework)
		// Tag by the resolved commit, never the ref: a reused branch name
		// would retag onto newer content and orphan the rollback target.
		if commit != "" {
			buildReq.CommitSHA = commit
			m.setCommit(ctx, commit)
			dep = rt.beginManualForgeDeployment(ctx, name, m.repoURL, commit)
		}
		rt.emitStep(id, "detecting", "done")
	}

	rt.emitStep(id, "building", "running")
	rt.logDroppedLinks(buildReq.SourceDir, m.progress)
	tag, err := rt.builder.Deploy(ctx, buildReq, m.progress)
	_, canceled := rt.cancels.Canceled(id)
	if err != nil {
		rt.emitStep(id, "building", "failed")
	} else {
		rt.emitStep(id, "building", "done")
		// No separate registry push exists for a single-node control plane:
		// the image loads straight into the local engine.
		rt.emitStep(id, "pushing", "done")
		rt.emitStep(id, "deploying", "done")
	}
	m.finish(err)
	switch {
	case err == nil:
		dep.finish(ctx, githubapp.DeploymentSuccess, "deployed")
	case canceled:
		dep.finish(ctx, githubapp.DeploymentInactive, "deploy canceled")
	default:
		dep.finish(ctx, githubapp.DeploymentFailure, "deploy failed")
	}
	if err != nil {
		if canceled {
			rt.logger.Info("api: trigger build canceled", slog.String("name", name), slog.String("attempt_id", id))
			return
		}
		// Logged, not returned: a build failure can carry internal detail
		// (daemon paths, registry hosts) and no HTTP response is left to write.
		rt.logger.Error("api: trigger build failed", slog.String("error", err.Error()), slog.String("name", name), slog.String("repo_url", redactURLCredentials(m.repoURL)), slog.String("ref", m.ref))
		return
	}
	rt.logger.Info("api: manual build triggered", slog.String("name", name), slog.String("repo_url", redactURLCredentials(m.repoURL)), slog.String("ref", m.ref), slog.String("build_type", m.buildType), slog.String("tag", tag))
	rt.nudgeReconciler()
}

// beginManualForgeDeployment reports a manual build when it builds the app's
// own git source. Uploads, pushed mirrors and other repos are skipped.
func (rt *Router) beginManualForgeDeployment(ctx context.Context, name, repoURL, commit string) *forgeDeployment {
	if rt.gitSources == nil {
		return nil
	}
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if err != nil || gs == nil || !sameRepoURL(gs.RepoURL, repoURL) {
		return nil
	}
	return rt.beginForgeDeployment(ctx, name, *gs, commit, forgeEnvProduction, forgeEnvProduction, "")
}

// keepStoredDomains swaps the domains snapshotted when the build was
// triggered for the stored ones, so a domain attached while the build ran
// (the first build can take minutes) survives the save that ends it.
func (rt *Router) keepStoredDomains(ctx context.Context, desired *store.DesiredService) error {
	cur, err := rt.apps.GetDesiredService(ctx, desired.Name)
	if err != nil {
		if errors.Is(err, store.ErrServiceNotFound) {
			return nil
		}
		return err
	}
	desired.Domains = cur.Domains
	// A git build carries no volumes of its own: keep the ones attached to the running app.
	if len(desired.Volumes) == 0 {
		desired.Volumes = cur.Volumes
	}
	return nil
}

// sameRepository also compares hosts and, for http(s), ports; and an unreadable URL never matches.
func sameRepository(a, b string) bool {
	x, errX := reporef.ParseWithHost(a, "")
	y, errY := reporef.ParseWithHost(b, "")
	if errX != nil || errY != nil || x.Host != y.Host || x.Identity() != y.Identity() {
		return false
	}
	return !x.IsHTTP() || !y.IsHTTP() || explicitPort(x) == explicitPort(y)
}

// explicitPort drops the scheme's default port, so it compares equal to no port.
func explicitPort(r reporef.Ref) string {
	if (r.Scheme == reporef.SchemeHTTPS && r.Port == "443") || (r.Scheme == reporef.SchemeHTTP && r.Port == "80") {
		return ""
	}
	return r.Port
}

// applyStoredStaticSettings gives a static build the connected git source's SPA flag and, for the
// same repository, the build command a push runs. Queued and held builds apply it at replay.
func (rt *Router) applyStoredStaticSettings(ctx context.Context, name string, req triggerBuildRequest, buildType string, buildReq *deploy.Request) error {
	if buildType != spec.BuildStatic || rt.gitSources == nil {
		return nil
	}
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load git source: %w", err)
	}
	if gs.StaticSPA {
		buildReq.Service.Static = &spec.StaticOptions{SPA: true}
	}
	if req.Build.Path == "" && gs.BuildCommand != "" && sameRepository(gs.RepoURL, req.RepoURL) {
		buildReq.Service.Build.Command, buildReq.Service.Build.Publish = gs.BuildCommand, gs.PublishDir
	}
	return nil
}
