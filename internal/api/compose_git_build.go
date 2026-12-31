package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/deploy/secretscan"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// serviceBuilder is the optional Builder method that builds one image and
// leaves desired state alone. *deploy.Pipeline has it.
type serviceBuilder interface {
	BuildService(ctx context.Context, req deploy.Request, progress func(build.ProgressEvent)) (deploy.ImageResolution, error)
}

// repoComposeResult is a compose file that no longer needs its checkout, plus
// the images built for it, keyed by the reference the file names.
type repoComposeResult struct {
	body  []byte
	built map[string]deploy.ImageResolution
	// claimed are services with no app yet whose image repo this deploy claimed;
	// the caller releases them when the deploy does not save them.
	claimed []string
	// profiles are the compose profiles the builds were chosen for, so the deploy enables the same ones.
	profiles []string
}

// checkoutCommit is the commit a checkout is at, or ref when it is not a repository.
func checkoutCommit(dir, ref string) string {
	// ref: 027a6c629fbd
	repo, err := git.PlainOpenWithOptions(dir, &git.PlainOpenOptions{DetectDotGit: false})
	if err != nil {
		return ref
	}
	head, err := repo.Head()
	if err != nil {
		return ref
	}
	return head.Hash().String()
}

// resolveRepoCompose inlines the repository files body refers to and builds its
// build: services from the checkout in dir. A non-zero status refuses the deploy.
func (rt *Router) resolveRepoCompose(ctx context.Context, name string, gs store.GitSource, dir, ref string, body []byte, profiles []string) (repoComposeResult, int, string) {
	members, err := rt.composeMembers(ctx, name)
	if err != nil {
		rt.logger.Error("api: compose git source: list services failed", slog.String("error", err.Error()), slog.String("name", name))
		return repoComposeResult{}, http.StatusInternalServerError, "internal error"
	}
	return rt.buildRepoCompose(ctx, name, gs.ComposePath, dir, checkoutCommit(dir, ref), body, members, appInterpVars(members), nil, profiles, composeBuildTee(ctx))
}

// buildRepoCompose is resolveRepoCompose for source that may not be a git checkout.
// withheld names the variables this caller may not put into a build. tee, when set, also receives every progress event.
func (rt *Router) buildRepoCompose(ctx context.Context, name, composePath, dir, commit string, body []byte, members []store.DesiredService, vars map[string]string, withheld map[string]bool, profiles []string, tee func(build.ProgressEvent)) (repoComposeResult, int, string) {
	resolved, err := compose.ResolveRepo(body, compose.RepoSource{
		Root: dir, ComposePath: composePath, Vars: vars, Withheld: withheld, Profiles: profiles,
		ImageFor: func(service string) string { return name + "-" + service + ":" + commit },
	})
	if err != nil {
		return repoComposeResult{}, http.StatusUnprocessableEntity, err.Error()
	}
	if limit := rt.runtimeSettings.Limit(ctx, runtimesettings.KeyComposeRepoMaxBuilds); len(resolved.Builds) > limit {
		return repoComposeResult{}, http.StatusUnprocessableEntity, fmt.Sprintf("this compose file builds %d services, over the limit of %d (compose.repo_max_builds)", len(resolved.Builds), limit)
	}
	if err := rt.scanInlined(ctx, name, resolved.Inlined); err != nil {
		return repoComposeResult{}, http.StatusUnprocessableEntity, deployErrorMessage(err)
	}
	out := repoComposeResult{body: resolved.Body, built: map[string]deploy.ImageResolution{}, profiles: profiles}
	if len(resolved.Notes) == 0 && len(resolved.Builds) == 0 {
		return out, 0, ""
	}
	progress, done := rt.composeBuildProgress(ctx)
	defer done()
	if tee != nil {
		record := progress
		progress = func(ev build.ProgressEvent) {
			record(ev)
			tee(ev)
		}
	}
	for _, n := range resolved.Notes {
		progress(build.ProgressEvent{Step: "compose", Log: "note: " + n, Stream: "stderr"})
	}
	if len(resolved.Builds) == 0 {
		return out, 0, ""
	}
	builder, ok := rt.builder.(serviceBuilder)
	if !ok {
		return repoComposeResult{}, http.StatusNotImplemented, "this compose file uses build:, but builds are not configured on this control plane"
	}
	// Held through the builds, so no other request can take a new name and its image repo in between.
	defer lockNewBuildNames(name, members, resolved.Builds)()
	claimed, status, msg := rt.claimBuildRepos(ctx, name, members, resolved.Builds)
	if status != 0 {
		return repoComposeResult{}, status, msg
	}
	out.claimed = claimed
	for i, b := range resolved.Builds {
		if i > 0 {
			// An existing member can be deleted, and its name taken, while an earlier service built.
			if status, msg := rt.recheckBuildRepo(ctx, name, b); status != 0 {
				rt.dropUnsavedClaims(ctx, claimed)
				return repoComposeResult{}, status, msg
			}
		}
		req := deploy.Request{
			ServiceName: name + "-" + b.Service, SourceDir: dir, CommitSHA: commit, ImageRepo: name + "-" + b.Service,
			Target: b.Target, AttemptID: build.AttemptFrom(ctx),
			Service: spec.Service{
				Build:   spec.Build{Type: spec.BuildDockerfile, BaseDirectory: b.ContextDir, Path: b.Dockerfile, Args: b.Args},
				Runtime: &spec.RuntimeOptions{Platform: b.Platform},
			},
		}
		res, err := builder.BuildService(ctx, req, progress)
		if err != nil {
			rt.dropUnsavedClaims(ctx, claimed)
			rt.logger.Warn("api: compose git source: build failed", slog.String("name", name), slog.String("service", b.Service))
			return repoComposeResult{}, http.StatusUnprocessableEntity, deployErrorMessage(err)
		}
		out.built[req.ImageRepo+":"+commit] = res
	}
	return out, 0, ""
}

// scanInlined applies the secret scan policy of each service to the repository
// content copied into the compose file, before anything is built or saved.
func (rt *Router) scanInlined(ctx context.Context, name string, inlined []compose.RepoInline) error {
	if rt.secretScan == nil {
		return nil
	}
	for _, in := range inlined {
		app := name
		if in.Service != "" {
			app = name + "-" + in.Service
		}
		if err := rt.secretScan.BeforeDeploy(ctx, secretscan.Input{App: app, AttemptID: build.AttemptFrom(ctx), Files: in.Files, Env: in.Env}); err != nil {
			return fmt.Errorf("deploy: service %q: %w", app, err)
		}
	}
	return nil
}

// lockNewBuildNames locks, in sorted order, the built names that are not members yet.
func lockNewBuildNames(name string, members []store.DesiredService, builds []compose.RepoBuild) func() {
	var names []string
	for _, b := range builds {
		if n := name + "-" + b.Service; !composeHadService(members, n) {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	unlocks := make([]func(), 0, len(names))
	for _, n := range names {
		unlocks = append(unlocks, lockAppName(n))
	}
	return func() {
		for _, unlock := range slices.Backward(unlocks) {
			unlock()
		}
	}
}

// claimBuildRepos claims every image repo before the first build writes a tag, and
// returns the new claims of services that are not members yet. A refusal keeps none.
func (rt *Router) claimBuildRepos(ctx context.Context, name string, members []store.DesiredService, builds []compose.RepoBuild) (claimed []string, status int, msg string) {
	if status, msg := rt.refuseForeignBuilds(ctx, name, members, builds); status != 0 {
		return nil, status, msg
	}
	for _, b := range builds {
		repo := name + "-" + b.Service
		owner, err := rt.apps.ImageRepoOwner(ctx, normalizeImageRepo(repo))
		if err != nil {
			rt.dropUnsavedClaims(ctx, claimed)
			return nil, http.StatusInternalServerError, "could not verify the image repo is unused"
		}
		if status, msg := rt.checkFinalImageRepo(ctx, repo, repo, true); status != 0 {
			rt.dropUnsavedClaims(ctx, claimed)
			return nil, status, msg
		}
		if owner == "" && !composeHadService(members, repo) {
			claimed = append(claimed, repo)
		}
	}
	return claimed, 0, ""
}

// recheckBuildRepo repeats the ownership checks for one service right before its build.
func (rt *Router) recheckBuildRepo(ctx context.Context, name string, b compose.RepoBuild) (int, string) {
	members, err := rt.composeMembers(ctx, name)
	if err != nil {
		return http.StatusConflict, "not deployed: the stack changed while it was building"
	}
	if status, msg := rt.refuseForeignBuilds(ctx, name, members, []compose.RepoBuild{b}); status != 0 {
		return status, msg
	}
	return rt.checkFinalImageRepo(ctx, name+"-"+b.Service, name+"-"+b.Service, true)
}

// dropUnsavedClaims frees claims of names that still have no app. The caller holds the name locks.
func (rt *Router) dropUnsavedClaims(ctx context.Context, claimed []string) {
	ctx = context.WithoutCancel(ctx)
	for _, n := range claimed {
		if _, err := rt.apps.GetDesiredService(ctx, n); errors.Is(err, store.ErrServiceNotFound) {
			rt.releaseImageRepoClaim(ctx, n)
		}
	}
}

// releaseBuildClaims is dropUnsavedClaims for a caller that holds no name lock.
func (rt *Router) releaseBuildClaims(ctx context.Context, claimed []string) {
	for _, n := range claimed {
		unlock := lockAppName(n)
		rt.dropUnsavedClaims(ctx, []string{n})
		unlock()
	}
}

// refuseForeignBuilds runs before any build, so a compose file can never retag
// the image of an app outside its own stack.
func (rt *Router) refuseForeignBuilds(ctx context.Context, name string, members []store.DesiredService, builds []compose.RepoBuild) (int, string) {
	names := make([]string, len(builds))
	for i, b := range builds {
		names[i] = name + "-" + b.Service
	}
	rec := httptest.NewRecorder()
	if rt.refuseForeignServiceNames(ctx, rec, name, members, names) {
		return 0, ""
	}
	return rec.Code, importErrorText(rec.Body.Bytes())
}

// composeBuildProgress streams build output into the attempt's own log.
func (rt *Router) composeBuildProgress(ctx context.Context) (progress func(build.ProgressEvent), done func()) {
	id := build.AttemptFrom(ctx)
	if rt.deployRecorder == nil || id == "" {
		return build.SlogProgress(rt.logger), func() {}
	}
	rt.deployRecorder.Start(id)
	return rt.deployRecorder.Progress(id), func() { rt.deployRecorder.Finish(context.WithoutCancel(ctx), id) }
}

// pinBuiltImages records the image ID of every service that runs an image built
// here, so signature checks and image verification treat it like any other build.
// A rollback carries no build result, so its ID comes from the attempt that built it,
// never from the compose text.
func (rt *Router) pinBuiltImages(ctx context.Context, services []store.DesiredService, built map[string]deploy.ImageResolution) (map[string]deploy.ImageResolution, error) {
	out := map[string]deploy.ImageResolution{}
	for i := range services {
		svc := &services[i]
		if !strings.HasPrefix(svc.Image, svc.Name+":") {
			continue
		}
		res, ok := built[svc.Image]
		if !ok && rt.deployAttempts != nil {
			err := rt.walkDeployAttempts(ctx, svc.Name, func(a store.DeployAttempt) bool {
				res, ok = builtResolution([]store.DeployAttempt{a}, svc.Image)
				return ok
			})
			if err != nil {
				return nil, fmt.Errorf("list deploy attempts of %q: %w", svc.Name, err)
			}
		}
		if !ok {
			continue
		}
		out[svc.Name] = res
		if res.LocalID != "" {
			svc.ImageID, svc.ImageIDRef = res.LocalID, svc.Image
		}
	}
	return out, nil
}

// builtResolution is the newest successful local build that produced image.
func builtResolution(attempts []store.DeployAttempt, image string) (deploy.ImageResolution, bool) {
	var newest store.DeployAttempt
	for _, a := range attempts {
		if a.Image != image || a.DigestReason != store.DigestReasonLocalBuild || a.ImageDigest == "" || a.Status != store.DeployAttemptStatusSucceeded {
			continue
		}
		if newest.ID == "" || a.StartedAt.After(newest.StartedAt) {
			newest = a
		}
	}
	if newest.ID == "" {
		return deploy.ImageResolution{}, false
	}
	return deploy.ImageResolution{Image: image, Digest: newest.ImageDigest, LocalID: newest.ImageDigest, Reason: store.DigestReasonLocalBuild}, true
}

// composeFilesChanged compares the plain files of two releases; secret files are
// tracked by the secret store and force a recreate on their own.
func composeFilesChanged(prev, next store.DesiredService) bool {
	index := func(files []store.ServiceFile) map[string]string {
		m := map[string]string{}
		for _, f := range files {
			if !f.Secret {
				m[f.Path] = f.Mode + " " + f.Hash
			}
		}
		return m
	}
	a, b := index(prev.Files), index(next.Files)
	if len(a) != len(b) {
		return true
	}
	for p, h := range b {
		if a[p] != h {
			return true
		}
	}
	return false
}
