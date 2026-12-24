package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/gitsshkey"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/sourcecache"
	"github.com/glincker/levelrail/internal/store"
)

// gitCopySource returns the git source a copy of svc is built from, or answers why it cannot be built now.
func (rt *Router) gitCopySource(w http.ResponseWriter, r *http.Request, svc store.DesiredService) (*store.GitSource, bool) {
	ctx := r.Context()
	gs, why, err := rt.candidateGitSource(ctx, svc.Name)
	if err != nil {
		rt.internalError(w, "api: build a copy: load git source failed", err, slog.String("name", svc.Name))
		return nil, false
	}
	if gs == nil {
		writeError(w, http.StatusBadRequest, why)
		return nil, false
	}
	if gitsshkey.IsSSHURL(gs.RepoURL) {
		if msg := rt.sshTriggerRefusal(ctx, svc.Name, gs.RepoURL); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return nil, false
		}
	}
	if rt.buildsHeld(ctx) {
		writeError(w, http.StatusConflict, "builds are paused on this server, try again when they resume")
		return nil, false
	}
	if status, msg := rt.checkFinalImageRepo(ctx, svc.Name, rt.ownImageRepo(ctx, svc.Name, svc.Image), true); status != 0 {
		writeError(w, status, msg)
		return nil, false
	}
	return gs, true
}

// startCandidateBuild records c and builds it in the background from the app's own git source.
func (rt *Router) startCandidateBuild(w http.ResponseWriter, r *http.Request, svc store.DesiredService, c store.DeployCandidate, start candidateStart) {
	ctx := r.Context()
	gs, ok := rt.gitCopySource(w, r, svc)
	if !ok {
		return
	}
	if c.GitRef == "" {
		c.GitRef = productionBranch(*gs)
	}
	var err error
	if c.AttemptID, err = store.NewDeployAttemptID(); err != nil {
		rt.internalError(w, "api: deploy candidate: mint build id failed", err)
		return
	}
	buildCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rt.appBuildTimeout(ctx, svc.Name))
	// Registered before the row exists, so a cleanup pass never takes the build for an abandoned one.
	rt.candidateBuilds.Store(c.ID, cancel)
	if !rt.createCandidateRow(w, r, c) {
		rt.candidateBuilds.Delete(c.ID)
		cancel()
		return
	}
	go func() {
		defer cancel()
		defer rt.candidateBuilds.Delete(c.ID)
		rt.buildCandidate(buildCtx, svc, *gs, c, start)
	}()
	rt.writeCandidateState(w, r, http.StatusAccepted, svc)
}

func (rt *Router) cancelCandidateBuild(id string) {
	if v, ok := rt.candidateBuilds.Load(id); ok {
		if cancel, ok := v.(context.CancelFunc); ok {
			cancel()
		}
	}
}

// buildCandidate builds c, starts it and records the outcome. The build log is kept
// under the copy's own name, so the app's deploy history stays what really went live.
func (rt *Router) buildCandidate(ctx context.Context, svc store.DesiredService, gs store.GitSource, c store.DeployCandidate, start candidateStart) {
	defer rt.ownAttempt(c.AttemptID)()
	progress := build.SlogProgress(rt.logger)
	if rt.deployRecorder != nil {
		rt.deployRecorder.Start(c.AttemptID)
		progress = rt.deployRecorder.Progress(c.AttemptID)
	}
	if err := rt.deployAttempts.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: c.AttemptID, ServiceName: c.ServiceName, Source: store.DeployAttemptSourceManual, Branch: c.GitRef,
		Status: store.DeployAttemptStatusRunning, StartedAt: time.Now(),
	}); err != nil {
		rt.logger.Warn("api: deploy candidate: record build failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
	}
	err := rt.buildAndRunCandidate(ctx, svc, gs, &c, start, progress)

	// The outcome is written even when the build was canceled or timed out.
	done := context.WithoutCancel(ctx)
	if rt.deployRecorder != nil {
		rt.deployRecorder.Finish(done, c.AttemptID)
	}
	status, msg := store.DeployAttemptStatusSucceeded, ""
	if err != nil {
		status, msg = store.DeployAttemptStatusFailed, deployErrorMessage(err)
	}
	if ferr := rt.deployAttempts.FinishDeployAttempt(done, c.AttemptID, status, time.Now(), msg); ferr != nil && !errors.Is(err, errCandidateGone) {
		rt.logger.Warn("api: deploy candidate: finish build record failed", slog.String("name", svc.Name), slog.String("error", ferr.Error()))
	}
	if err == nil || errors.Is(err, errCandidateGone) {
		return
	}
	rt.logger.Error("api: deploy candidate failed", slog.String("name", svc.Name), slog.String("ref", c.GitRef), slog.String("error", msg))
	defer lockCandidate(svc.Name)()
	c.Status, c.Reason = store.DeployCandidateFailed, msg
	if uerr := rt.candidates.UpdateDeployCandidate(done, c); uerr != nil && !errors.Is(uerr, store.ErrDeployCandidateNotFound) {
		rt.logger.Warn("api: deploy candidate: record failure failed", slog.String("name", svc.Name), slog.String("error", uerr.Error()))
	}
	if _, derr := rt.deleteApp(done, c.ServiceName); derr != nil && !errors.Is(derr, store.ErrServiceNotFound) {
		rt.logger.Warn("api: deploy candidate: remove failed copy failed, retried later", slog.String("name", svc.Name), slog.String("error", derr.Error()))
	}
}

type routerCandidateBuilder struct{ rt *Router }

func (b routerCandidateBuilder) Deploy(ctx context.Context, req deploy.Request, progress func(build.ProgressEvent)) (string, error) {
	return b.rt.buildAndDeploy(ctx, req, progress)
}

func (rt *Router) buildAndRunCandidate(ctx context.Context, svc store.DesiredService, gs store.GitSource, c *store.DeployCandidate, start candidateStart, progress func(build.ProgressEvent)) error {
	image, imageID, commit, err := rt.buildGitCopy(ctx, svc, gs, c.GitRef, c.AttemptID, progress)
	c.CommitSHA = commit
	if err != nil {
		return err
	}
	defer lockCandidate(svc.Name)()
	return rt.runCandidate(ctx, *c, image, imageID, start)
}

// buildGitCopy builds ref of the app's git source for a copy that runs beside the live app. It
// returns the image, its ID for a local build, and the commit, which is also set when the build fails.
func (rt *Router) buildGitCopy(ctx context.Context, svc store.DesiredService, gs store.GitSource, ref, attemptID string, progress func(build.ProgressEvent)) (image, imageID, commit string, err error) {
	if err := rt.envContractBuildRefusal(ctx, &svc, appEventActorSystem); err != nil {
		return "", "", commit, err
	}
	token, scope, err := rt.resolveGitSourceDeployCredential(ctx, svc.Name)
	if err != nil {
		return "", "", commit, err
	}
	rt.emitStep(attemptID, "detecting", "running")
	dir, sha, cleanup, err := rt.fetch(withCommitSigningApp(sourcecache.WithScope(ctx, scope), svc.Name), gs.RepoURL, ref, token)
	if err != nil {
		rt.emitStep(attemptID, "detecting", "failed")
		return "", "", commit, err
	}
	defer cleanup()
	commit = sha
	if commit == "" {
		return "", "", commit, candidateRefusedError("the commit of " + ref + " could not be resolved")
	}
	rt.emitStep(attemptID, "detecting", "done")
	repo := rt.ownImageRepo(ctx, svc.Name, svc.Image)
	// Building the live commit again would move the tag the live app runs from.
	if svc.Image == repo+":"+commit {
		return "", "", commit, candidateRefusedError("this commit is already live")
	}
	gitBuild, err := gs.SpecBuild()
	if err != nil {
		return "", "", commit, err
	}
	if err := rt.deployAttempts.SetDeployAttemptCommit(ctx, attemptID, repo+":"+commit, commit); err != nil {
		rt.logger.Warn("api: build a copy: record commit failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
	}
	req := deploy.Request{
		ServiceName: svc.Name, Service: specServiceFromDesired(svc, gitBuild), Stored: &svc, SourceDir: dir, CommitSHA: commit,
		ImageRepo: repo, AttemptID: attemptID, ProjectID: svc.ProjectID,
	}
	rt.applyAppBuildSettings(ctx, svc.Name, &req)
	rt.ensureNextActionsKey(ctx, &req, svc.Name, "")
	rt.emitStep(attemptID, "building", "running")
	image, imageID, err = deploy.BuildCandidate(ctx, routerCandidateBuilder{rt}, req, progress)
	if err != nil {
		rt.emitStep(attemptID, "building", "failed")
		return "", "", commit, err
	}
	rt.emitStep(attemptID, "building", "done")
	return image, imageID, commit, nil
}

// removeCandidate deletes the copy, then the row, so a failure leaves the row for the next pass.
// It is safe to repeat. The row is marked first and stays gated and hidden until the copy is gone.
func (rt *Router) removeCandidate(ctx context.Context, c store.DeployCandidate) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cloneRollbackTimeout)
	defer cancel()
	if err := rt.candidates.MarkDeployCandidateRemoving(ctx, c.ID); err != nil {
		return err
	}
	teardownErr, err := rt.deleteApp(ctx, c.ServiceName)
	if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
		return err
	}
	if teardownErr != nil {
		rt.logger.Warn("api: deploy candidate teardown pending", slog.String("name", c.ServiceName), slog.String("error", teardownErr.Error()))
	}
	if d, ok := rt.deployAttempts.(interface {
		DeleteDeployAttempts(ctx context.Context, ids []string) error
	}); ok && c.AttemptID != "" {
		if err := d.DeleteDeployAttempts(ctx, []string{c.AttemptID}); err != nil {
			return err
		}
	}
	return rt.candidates.DeleteDeployCandidate(ctx, c.ID)
}

// removeAppCandidate drops the candidate of a deleted app; what fails is retried by the cleanup pass.
func (rt *Router) removeAppCandidate(ctx context.Context, app string) {
	c, err := rt.candidates.GetDeployCandidate(ctx, app)
	if errors.Is(err, store.ErrDeployCandidateNotFound) {
		return
	}
	if err == nil {
		rt.cancelCandidateBuild(c.ID)
		unlock := lockCandidate(app)
		err = rt.removeCandidate(ctx, c)
		unlock()
	}
	if err != nil {
		rt.logger.Warn("api: delete app: remove deploy candidate failed, retried later", slog.String("name", app), slog.String("error", err.Error()))
	}
}

// StartDeployCandidateSweeper keeps candidates in line with their rows until ctx ends.
func (rt *Router) StartDeployCandidateSweeper(ctx context.Context) {
	every := func(ctx context.Context) time.Duration {
		return time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyDeployCandidateSweepIntervalSecs)) * time.Second
	}
	footprint.AfterVar(ctx, every(ctx), every, func(ctx context.Context) {
		if err := rt.SweepDeployCandidates(ctx, time.Now()); err != nil {
			rt.logger.Warn("api: deploy candidate cleanup failed", slog.String("error", err.Error()))
		}
	})
}

// SweepDeployCandidates looks at every row as it is now and does what is missing: it removes
// candidates that expired, went live, lost their app or were being removed, and fails builds
// a restart interrupted. Running it again changes nothing.
func (rt *Router) SweepDeployCandidates(ctx context.Context, now time.Time) error {
	list, err := rt.candidates.ListDeployCandidates(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, c := range list {
		if err := rt.sweepCandidate(ctx, c, now); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (rt *Router) sweepCandidate(ctx context.Context, listed store.DeployCandidate, now time.Time) error {
	app, err := rt.apps.GetDesiredService(ctx, listed.AppName)
	gone := errors.Is(err, store.ErrServiceNotFound)
	if err != nil && !gone {
		return err
	}
	expired := !now.Before(listed.ExpiresAt)
	if gone || expired {
		rt.cancelCandidateBuild(listed.ID)
	}
	defer lockCandidate(listed.AppName)()
	// Read again under the lock: the build may have finished since the list.
	c, err := rt.candidates.GetDeployCandidate(ctx, listed.AppName)
	if errors.Is(err, store.ErrDeployCandidateNotFound) || (err == nil && c.ID != listed.ID) {
		return nil
	}
	if err != nil {
		return err
	}
	if gone || expired || c.Status == store.DeployCandidateRemoving || candidateIsLive(c, *app) {
		if err := rt.removeCandidate(ctx, c); err != nil {
			return err
		}
		rt.nudgeReconciler()
		return nil
	}
	if _, running := rt.candidateBuilds.Load(c.ID); c.Status == store.DeployCandidateBuilding && !running {
		c.Status, c.Reason = store.DeployCandidateFailed, "the server restarted while this version was being prepared, start it again"
		if err := rt.candidates.UpdateDeployCandidate(ctx, c); err != nil && !errors.Is(err, store.ErrDeployCandidateNotFound) {
			return err
		}
	}
	if c.Status == store.DeployCandidateFailed {
		if _, err := rt.deleteApp(ctx, c.ServiceName); err != nil && !errors.Is(err, store.ErrServiceNotFound) {
			return err
		}
	}
	return nil
}
