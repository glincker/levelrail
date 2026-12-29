package api

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/cdn"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/sourcecache"
	"github.com/glincker/levelrail/internal/store"
)

// A static site has no container, so its candidate is a directory of built files. No service and no
// site row exist for it: the ingress serves the files from the candidate row, always behind the sign-in.

func staticCandidateNotes() []string {
	// ref: 306a1a9bcabd
	return []string{
		"The copy serves the built files only: forms and rules that forward a path to another app do not work in it.",
		"The build uses the site's own build settings and variables, and making it live publishes exactly the files you tried.",
	}
}

// staticGitSource returns the connected source when it builds this static site.
func (rt *Router) staticGitSource(ctx context.Context, name string) (*store.GitSource, string, error) {
	if rt.gitSources == nil || rt.gitSourceSecrets == nil || rt.builder == nil {
		return nil, "building is not configured on this control plane", nil
	}
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if errors.Is(err, store.ErrGitSourceNotFound) || (err == nil && (gs == nil || gs.RepoURL == "")) {
		return nil, "this site has no connected git source, connect one to try a version of it", nil
	}
	if err != nil {
		return nil, "", fmt.Errorf("load git source: %w", err)
	}
	if !isStaticPreviewSource(*gs) {
		return nil, "the connected git source does not build this app as a static site", nil
	}
	return gs, "", nil
}

// buildAndRunStaticCandidate builds the files of c into a directory of their own and serves them.
func (rt *Router) buildAndRunStaticCandidate(ctx context.Context, svc store.DesiredService, from gitCopyFrom, c *store.DeployCandidate, start candidateStart, progress func(build.ProgressEvent)) error {
	dir, commit, cleanup, err := rt.fetchGitCopy(ctx, svc, from, c.GitRef, c.AttemptID)
	c.CommitSHA = commit
	if err != nil {
		return err
	}
	defer cleanup()
	if live, err := rt.staticReleaseIsLive(ctx, svc.Name, commit); err != nil {
		return err
	} else if live {
		return candidateRefusedError("this commit is already live")
	}
	gitBuild, err := from.source.SpecBuild()
	if err != nil {
		return err
	}
	repo := rt.ownImageRepo(ctx, svc.Name, svc.Image)
	if err := rt.deployAttempts.SetDeployAttemptCommit(ctx, c.AttemptID, repo+":"+commit, commit); err != nil {
		rt.logger.Warn("api: deploy candidate: record commit failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
	}
	svcSpec := specServiceFromDesired(svc, gitBuild)
	svcSpec.Static = from.source.StaticOptions()
	req := deploy.Request{
		ServiceName: svc.Name, Service: svcSpec, Stored: &svc, SourceDir: dir, CommitSHA: commit, ImageRepo: repo,
		AttemptID: c.AttemptID, ProjectID: svc.ProjectID, CandidateTree: c.ServiceName,
	}
	rt.applyAppBuildSettings(ctx, svc.Name, &req)
	req.ProxyAuthorizer = rt.proxyScopeAuthorizer(svc.Name)
	rt.emitStep(c.AttemptID, "building", "running")
	tree, stats, err := deploy.BuildStaticCandidate(ctx, routerCandidateBuilder{rt}, req, rt.staticRootDir, progress)
	if err != nil {
		rt.emitStep(c.AttemptID, "building", "failed")
		return err
	}
	rt.emitStep(c.AttemptID, "building", "done")

	defer lockCandidate(svc.Name)()
	cur, err := rt.builtCandidate(ctx, *c, start)
	if err != nil {
		return err
	}
	app, err := rt.apps.GetDesiredService(ctx, svc.Name)
	if err != nil {
		return fmt.Errorf("load app: %w", err)
	}
	cur.StaticDir, cur.StaticDigest = tree, stats.Digest
	if cur.BaseImage, cur.ConfigHash, err = rt.candidateBase(ctx, cur, *app); err != nil {
		return err
	}
	cur.Status, cur.Reason, cur.CommitSHA, cur.AttemptID = store.DeployCandidateRunning, "", commit, c.AttemptID
	if err := rt.candidates.UpdateDeployCandidate(ctx, cur); errors.Is(err, store.ErrDeployCandidateNotFound) {
		return errCandidateGone
	} else if err != nil {
		return err
	}
	rt.nudgeReconciler()
	return nil
}

// candidateBase is what the app runs now and a fingerprint of its settings, to notice that either
// changed while c was on trial.
func (rt *Router) candidateBase(ctx context.Context, c store.DeployCandidate, app store.DesiredService) (base, hash string, err error) {
	if hash, err = rt.candidateConfigHash(ctx, app); err != nil || c.StaticDir == "" {
		return app.Image, hash, err
	}
	site, err := rt.lookupStaticSite(ctx, app.Name)
	if err != nil {
		return "", "", err
	}
	if site != nil {
		base = site.RootDir
	}
	reader, ok := rt.staticSites.(deploy.StaticSiteSettingsReader)
	if !ok {
		return base, hash, nil
	}
	// The built files carry the site's settings and rules, so publishing them would undo a later edit.
	settings, rules, err := reader.GetStaticSiteSettings(ctx, app.Name)
	if err != nil {
		return "", "", err
	}
	body, err := json.Marshal([]any{hash, settings, rules})
	if err != nil {
		return "", "", fmt.Errorf("hash site settings: %w", err)
	}
	sum := sha256.Sum256(body)
	return base, hex.EncodeToString(sum[:]), nil
}

// staticReleaseIsLive reports whether the site serves the release directory of commit.
func (rt *Router) staticReleaseIsLive(ctx context.Context, app, commit string) (bool, error) {
	site, err := rt.lookupStaticSite(ctx, app)
	if err != nil || site == nil || commit == "" {
		return false, err
	}
	return filepath.Clean(site.RootDir) == filepath.Join(rt.staticRootDir, app, commit), nil
}

func (rt *Router) staticCandidateIsLive(ctx context.Context, c store.DeployCandidate) bool {
	if c.Status != store.DeployCandidateRunning {
		return false
	}
	live, err := rt.staticReleaseIsLive(ctx, c.AppName, c.CommitSHA)
	if err != nil {
		rt.logger.Warn("api: deploy candidate: read the live site failed", slog.String("name", c.AppName), slog.String("error", err.Error()))
	}
	return live
}

func staticCandidateHealth(c store.DeployCandidate) (state, reason string) {
	if _, err := os.Stat(c.StaticDir); err != nil {
		return candidateStateFailed, "the files of the copy no longer exist, discard it and start again"
	}
	return candidateStateReady, ""
}

// removeCandidateFiles deletes what a static build of c left on disk; the cleanup pass tries again.
func (rt *Router) removeCandidateFiles(c store.DeployCandidate) {
	if rt.staticRootDir == "" {
		return
	}
	if err := deploy.RemoveStaticTree(rt.staticRootDir, c.ServiceName); err != nil {
		rt.logger.Warn("api: deploy candidate: remove files failed", slog.String("name", c.AppName), slog.String("error", err.Error()))
	}
}

// promoteStaticCandidate publishes exactly the files that were tried. There is no approval flow for a
// change of the served files, so a site that needs approval by now is refused.
func (rt *Router) promoteStaticCandidate(w http.ResponseWriter, r *http.Request, svc store.DesiredService, req promoteCandidateRequest) {
	ctx, name := r.Context(), svc.Name
	if rt.refuseIfProtectedEnvironment(w, r, name, hintRuntimeChangeProtected) {
		return
	}
	note, ok := rt.freezeGate(w, r, name, req.freezeOverride)
	if !ok {
		return
	}
	contractDone, ok := rt.envContractDeployGuard(w, r, &svc, true)
	if !ok {
		return
	}
	defer lockCandidate(name)()
	if rt.hasRunningDeployAttempt(ctx, name) {
		writeError(w, http.StatusConflict, "a deploy for this app is already running")
		return
	}
	// Read again under the lock: a discard or another promote may have won.
	c, err := rt.candidates.GetDeployCandidate(ctx, name)
	if errors.Is(err, store.ErrDeployCandidateNotFound) || (err == nil && c.StaticDir == "") {
		writeError(w, http.StatusNotFound, "no version is on trial for this app")
		return
	}
	reason := ""
	if err == nil {
		reason, err = rt.candidatePromoteBlock(ctx, c, svc, time.Now())
	}
	if err != nil {
		rt.internalError(w, "api: deploy candidate: check failed", err, slog.String("name", name))
		return
	}
	if reason != "" {
		writeError(w, http.StatusConflict, reason)
		return
	}
	if err := rt.checkExternalGate(ctx, name, c.AttemptID, "", c.CommitSHA); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err := store.SpendWriteGuard(ctx); err != nil {
		rt.internalError(w, "api: deploy candidate: not published", err, slog.String("name", name))
		return
	}
	if _, err := deploy.PublishCandidateTree(rt.staticRootDir, c.StaticDir, name, c.CommitSHA, c.StaticDigest); errors.Is(err, deploy.ErrCandidateTreeChanged) {
		writeError(w, http.StatusConflict, "the files that were tried are gone or changed; discard this trial and start a new one")
		return
	} else if err != nil {
		rt.internalError(w, "api: deploy candidate: publish files failed", err, slog.String("name", name))
		return
	}
	mark := ingress.PassMark()
	status, msg, cdnWarning := rt.repointStatic(ctx, store.DeployAttempt{
		ID: c.AttemptID, ServiceName: name, Image: rt.ownImageRepo(ctx, name, svc.Image) + ":" + c.CommitSHA, CommitSHA: c.CommitSHA,
		Branch: c.GitRef, Status: store.DeployAttemptStatusSucceeded, ImageDigest: c.StaticDigest, Snapshot: store.NewDeployAttemptSnapshot(svc),
	}, staticRepoint{reason: note, message: "Published the version that was tried at a private address", cdnTrigger: cdn.TriggerDeploy})
	if status != 0 {
		writeError(w, status, msg)
		return
	}
	contractDone()
	if err := rt.removeCandidate(ctx, c); err != nil {
		rt.logger.Warn("api: deploy candidate: cleanup after going live failed, retried later", slog.String("name", name), slog.String("error", err.Error()))
	}
	res := toAppResource(svc)
	writeJSON(w, http.StatusOK, deployTriggerResult{appResource: &res, CDNWarning: cdnWarning, Serving: rt.waitStaticServing(ctx, mark)})
}

// candidateSigningRefusal checks the tried commit again, so a signing rule that was added or changed
// during the trial also covers what goes live. Both the app and the app that holds the repository count.
func (rt *Router) candidateSigningRefusal(ctx context.Context, svc store.DesiredService, c store.DeployCandidate) error {
	if c.CommitSHA == "" {
		return nil
	}
	from, _, err := rt.trialSource(ctx, svc, c.StaticDir != "")
	if err != nil {
		return errors.New("the commit signature could not be checked, retry later")
	}
	// Without a source the commit cannot be read, so an app that requires signatures is refused below.
	repoURL, owner := "", svc.Name
	if from != nil {
		repoURL, owner = from.source.RepoURL, from.source.ServiceName
		if _, scope, err := rt.resolveGitSourceDeployCredential(ctx, owner); err == nil {
			ctx = sourcecache.WithScope(ctx, scope)
		}
	}
	err = rt.verifyCheckoutSigning(withCommitSigningApp(ctx, svc.Name), repoURL, c.CommitSHA)
	if err == nil && owner != svc.Name {
		err = rt.verifyCheckoutSigning(withCommitSigningApp(ctx, owner), repoURL, c.CommitSHA)
	}
	return err
}

type candidateServiceResource struct {
	// Name is the app a trial of this service is started on.
	Name string `json:"name"`
	// Service is its name in the repository.
	Service string `json:"service"`
	// FromGit is false for a service that runs a ready made image.
	FromGit bool `json:"from_git"`
	Active  bool `json:"active"`
	// Reason says why this service cannot have a trial now.
	Reason string `json:"reason,omitempty"`
}

// candidateServices lists the services deployed together with svc that the caller can try on their own.
func (rt *Router) candidateServices(r *http.Request, svc store.DesiredService) ([]candidateServiceResource, error) {
	ctx := r.Context()
	services, err := rt.visibleSharedServices(r, svc)
	if err != nil || len(services) == 0 {
		return nil, err
	}
	list, err := rt.candidates.ListDeployCandidates(ctx)
	if err != nil {
		return nil, fmt.Errorf("list versions on trial: %w", err)
	}
	active := make(map[string]bool, len(list))
	for _, c := range list {
		active[c.AppName] = true
	}
	out := make([]candidateServiceResource, 0, len(services))
	for _, s := range services {
		out = append(out, candidateServiceResource{
			Name: s.svc.Name, Service: cmp.Or(s.key, s.svc.Name), FromGit: s.from != nil, Active: active[s.svc.Name],
			Reason: rt.candidateUnavailable(ctx, s.svc),
		})
	}
	return out, nil
}
