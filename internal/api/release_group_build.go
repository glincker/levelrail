package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

// releaseBuilds holds the cancel func of each run still building, by run id.
var releaseBuilds sync.Map

type releaseBuildSource struct {
	svc  store.DesiredService
	from gitCopyFrom
}

// releaseBuildSourceFor checks that the caller may build this member and writes the refusal itself.
func (rt *Router) releaseBuildSourceFor(w http.ResponseWriter, r *http.Request, svc store.DesiredService) (releaseBuildSource, bool) {
	// ref: 82f8476b4edb
	if rt.builder == nil || rt.gitSources == nil || rt.gitSourceSecrets == nil {
		writeError(w, http.StatusConflict, svc.Name+": this server cannot build from git, give an image instead")
		return releaseBuildSource{}, false
	}
	from, why, err := rt.canaryGitSource(r.Context(), svc)
	if err != nil {
		rt.internalError(w, "api: release group: load git source", err, slog.String("name", svc.Name))
		return releaseBuildSource{}, false
	}
	if from == nil {
		writeError(w, http.StatusBadRequest, svc.Name+": "+why)
		return releaseBuildSource{}, false
	}
	if !rt.callerMayBuildFrom(w, r, svc, *from) || !rt.gitCopyReady(w, r, svc, from.source) {
		return releaseBuildSource{}, false
	}
	return releaseBuildSource{svc: svc, from: *from}, true
}

// launchReleaseGroupBuild answers 202, builds every git member, then asks for approval or rolls out.
func (rt *Router) launchReleaseGroupBuild(w http.ResponseWriter, r *http.Request, s releaseGroupStore, g store.ReleaseGroup, steps []deploy.GroupStep, sources map[string]releaseBuildSource) {
	actorType, actorID, actorName, ok := rt.currentActor(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	run, ok := rt.newReleaseGroupRun(w, r, s, g, deploy.GroupRunBuilding, steps)
	if !ok {
		return
	}
	started := toReleaseGroupRun(run)
	base := context.WithoutCancel(r.Context())
	ctx, cancel := context.WithCancel(base)
	releaseBuilds.Store(run.ID, cancel)
	go func() { //nolint:gosec // the run outlives the request
		defer cancel()
		defer releaseBuilds.Delete(run.ID)
		save := func(all []deploy.GroupStep) error { return rt.saveReleaseRun(base, s, &run, all) }
		status := deploy.BuildGroup(ctx, func(ctx context.Context, st *deploy.GroupStep) error {
			return rt.buildReleaseMember(ctx, sources[st.App], st)
		}, steps, save)
		if status == "" {
			status = rt.afterReleaseBuild(ctx, base, s, g, &run, steps, ApprovalActor{Type: actorType, ID: actorID, Name: actorName})
		}
		if status == "" {
			return
		}
		run.Status, run.FinishedAt = status, time.Now()
		_ = save(steps)
	}()
	writeJSON(w, http.StatusAccepted, started)
}

// buildReleaseMember builds one member at its ref and changes nothing. Only a failed build is
// kept in the app's deploy history, with its log.
func (rt *Router) buildReleaseMember(ctx context.Context, src releaseBuildSource, st *deploy.GroupStep) error {
	id, err := store.NewDeployAttemptID()
	if err != nil {
		return err
	}
	st.BuildID = id
	ctx, cancel := context.WithTimeout(ctx, rt.appBuildTimeout(ctx, src.svc.Name))
	defer cancel()
	defer rt.ownAttempt(id)()
	progress := build.SlogProgress(rt.logger)
	if rt.deployRecorder != nil {
		rt.deployRecorder.Start(id)
		progress = rt.deployRecorder.Progress(id)
	}
	started := time.Now().UTC()
	image, imageID, commit, err := rt.buildGitCopy(ctx, src.svc, src.from, st.Ref, id, progress)
	st.Commit = commit
	done := context.WithoutCancel(ctx)
	if err != nil {
		msg := deployErrorMessage(err)
		if serr := rt.deployAttempts.SaveDeployAttempt(done, store.DeployAttempt{
			ID: id, ServiceName: src.svc.Name, Source: store.DeployAttemptSourceManual, Branch: st.Ref,
			CommitSHA: commit, Status: store.DeployAttemptStatusRunning, StartedAt: started,
		}); serr != nil {
			rt.logger.Warn("api: release group: record failed build", slog.String("name", src.svc.Name), slog.String("error", serr.Error()))
		}
		if ferr := rt.deployAttempts.FinishDeployAttempt(done, id, store.DeployAttemptStatusFailed, time.Now(), msg); ferr != nil {
			rt.logger.Warn("api: release group: finish failed build", slog.String("name", src.svc.Name), slog.String("error", ferr.Error()))
		}
	}
	if rt.deployRecorder != nil {
		rt.deployRecorder.Finish(done, id)
	}
	if err != nil {
		return errors.New(deployErrorMessage(err))
	}
	st.Image, st.ImageID = image, imageID
	return nil
}
