package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	canaryInterruptedReason = "the server restarted while this version was being built, start it again"
	canaryNoLiveVersionMsg  = "deploy this app once first, there is no live version to share traffic with"
)

var errCanaryBuildAborted = errors.New("the canary was aborted while it was being built")

// canaryBuild is a canary whose image is still being built. Only the process that runs the build
// knows it; the outcome saved at the start tells the operator when a restart cut it short.
type canaryBuild struct {
	rel       store.CanaryRelease
	attemptID string
	startedAt time.Time
	cancel    context.CancelFunc
}

type canaryBuildResource struct {
	Ref string `json:"ref"`
	// Weight is the first share of traffic the version gets once it is built.
	Weight    int       `json:"weight"`
	StartedAt time.Time `json:"started_at"`
	// DeployID is the build record, kept under the hidden canary service.
	DeployID string `json:"deploy_id"`
}

func (rt *Router) runningCanaryBuild(app string) (*canaryBuild, bool) {
	v, ok := rt.canaryBuilds.Load(app)
	if !ok {
		return nil, false
	}
	b, ok := v.(*canaryBuild)
	return b, ok
}

// startCanaryBuild answers 202 and builds rel.GitRef in the background; the app gets no canary until the build succeeds.
func (rt *Router) startCanaryBuild(w http.ResponseWriter, r *http.Request, svc store.DesiredService, rel store.CanaryRelease) {
	ctx := r.Context()
	if svc.Image == "" || spec.IsPendingImage(svc.Image) {
		writeError(w, http.StatusConflict, canaryNoLiveVersionMsg)
		return
	}
	from, why, err := rt.canaryGitSource(ctx, svc)
	if err != nil {
		rt.internalError(w, "api: start canary: load git source", err, slog.String("name", svc.Name))
		return
	}
	if from == nil {
		writeError(w, http.StatusBadRequest, why)
		return
	}
	if reason := canaryServiceReason(svc, true); from.shared() && reason != "" {
		writeError(w, http.StatusConflict, reason)
		return
	}
	if !rt.callerMayBuildFrom(w, r, svc, *from) || !rt.gitCopyReady(w, r, svc, from.source) {
		return
	}
	id, err := store.NewDeployAttemptID()
	if err != nil {
		rt.internalError(w, "api: start canary: mint build id", err)
		return
	}
	buildCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rt.appBuildTimeout(ctx, svc.Name))
	b := &canaryBuild{rel: rel, attemptID: id, startedAt: time.Now().UTC(), cancel: cancel}
	if _, busy := rt.canaryBuilds.LoadOrStore(svc.Name, b); busy {
		cancel()
		writeError(w, http.StatusConflict, "a canary is already being built for this app, wait for it or abort it first")
		return
	}
	rt.recordCanaryBuildOutcome(ctx, rel, store.CanaryOutcomeBuildFailed, canaryInterruptedReason)
	go func() {
		defer cancel()
		defer rt.canaryBuilds.CompareAndDelete(svc.Name, b)
		rt.buildCanary(buildCtx, svc, *from, b)
	}()
	rt.writeCanary(w, r, http.StatusAccepted, svc.Name, store.CanaryRelease{}, false)
}

func (rt *Router) recordCanaryBuildOutcome(ctx context.Context, rel store.CanaryRelease, outcome, reason string) {
	rel.Image = rel.GitRef
	rt.recordCanaryOutcome(ctx, rel, outcome, reason)
}

// buildCanary builds b and starts the canary. The build record stays under the canary's own name,
// so the app's deploy history lists only what went live.
func (rt *Router) buildCanary(ctx context.Context, svc store.DesiredService, from gitCopyFrom, b *canaryBuild) {
	defer rt.ownAttempt(b.attemptID)()
	progress := build.SlogProgress(rt.logger)
	if rt.deployRecorder != nil {
		rt.deployRecorder.Start(b.attemptID)
		progress = rt.deployRecorder.Progress(b.attemptID)
	}
	if err := rt.deployAttempts.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: b.attemptID, ServiceName: b.rel.CanaryService, Source: store.DeployAttemptSourceManual, Branch: b.rel.GitRef,
		Status: store.DeployAttemptStatusRunning, StartedAt: b.startedAt,
	}); err != nil {
		rt.logger.Warn("api: canary build: record build failed", slog.String("name", svc.Name), slog.String("error", err.Error()))
	}
	image, imageID, commit, err := rt.buildGitCopy(ctx, svc, from, b.rel.GitRef, b.attemptID, progress)
	if err == nil {
		b.rel.Image, b.rel.CommitSHA = image, commit
		err = rt.placeBuiltCanary(ctx, svc.Name, b, imageID)
	}

	// The outcome is written even when the build was canceled or timed out.
	done := context.WithoutCancel(ctx)
	if rt.deployRecorder != nil {
		rt.deployRecorder.Finish(done, b.attemptID)
	}
	status, msg := store.DeployAttemptStatusSucceeded, ""
	if err != nil {
		status, msg = store.DeployAttemptStatusFailed, deployErrorMessage(err)
	}
	if ferr := rt.deployAttempts.FinishDeployAttempt(done, b.attemptID, status, time.Now(), msg); ferr != nil {
		rt.logger.Warn("api: canary build: finish build record failed", slog.String("name", svc.Name), slog.String("error", ferr.Error()))
	}
	if err == nil {
		return
	}
	defer lockCanary(svc.Name)()
	// An abort already said why this build ended.
	if cur, ok := rt.runningCanaryBuild(svc.Name); !ok || cur != b {
		return
	}
	rt.logger.Error("api: canary build failed", slog.String("name", svc.Name), slog.String("ref", b.rel.GitRef), slog.String("error", msg))
	rt.recordCanaryBuildOutcome(done, b.rel, store.CanaryOutcomeBuildFailed, msg)
}

// placeBuiltCanary starts the clone on the image just built. Builds take minutes, so everything
// that allowed the start is checked again, and an abort meanwhile wins.
func (rt *Router) placeBuiltCanary(ctx context.Context, name string, b *canaryBuild, imageID string) error {
	defer lockCanary(name)()
	if cur, ok := rt.runningCanaryBuild(name); !ok || cur != b {
		return errCanaryBuildAborted
	}
	if err := rt.recheckReleaseGates(ctx, name, releaseGates{}); err != nil {
		return err
	}
	source, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return fmt.Errorf("load app: %w", err)
	}
	if source.Image != b.rel.BaseImage {
		return canaryRefusedError("another version went live while this one was being built, start it again")
	}
	if reason := rt.canaryBlockReason(ctx, *source, true); reason != "" {
		return canaryRefusedError(reason)
	}
	unlock := lockAppName(b.rel.CanaryService)
	defer unlock()
	if taken, err := rt.canaryNameTaken(ctx, b.rel.CanaryService); err != nil {
		return err
	} else if taken != "" {
		return canaryRefusedError(taken)
	}
	clone := canaryClone(*source, b.rel.CanaryService, b.rel.Image)
	if imageID != "" {
		// A local build exists in no registry, so it must never be pulled.
		clone.ImageID, clone.ImageIDRef, clone.PullPolicy = imageID, b.rel.Image, ""
	}
	// Checked under the app's own name: its build record vouches for the image.
	signed := *source
	signed.Image, signed.ImageID, signed.ImageIDRef = clone.Image, clone.ImageID, clone.ImageIDRef
	if st, msg := rt.enforceServiceImageSignature(ctx, signed); st != 0 {
		return canaryRefusedError(msg)
	}
	if err := rt.runCanary(ctx, *source, clone, b.rel, unlock); err != nil {
		return err
	}
	rt.canaryBuilds.CompareAndDelete(name, b)
	return nil
}

// abortCanaryBuild stops a running canary build. The caller holds lockCanary.
func (rt *Router) abortCanaryBuild(name string) (store.CanaryRelease, bool) {
	b, ok := rt.runningCanaryBuild(name)
	if !ok || !rt.canaryBuilds.CompareAndDelete(name, b) {
		return store.CanaryRelease{}, false
	}
	b.cancel()
	return b.rel, true
}

const canaryBaseMovedMsg = "another version went live since this canary started; abort it and start again on top of the current version"

// canaryDeployBlock says why c may not take over svc now, or "". A canary built from the app's own
// source may replace a built release, but only the release it was compared with.
func (rt *Router) canaryDeployBlock(ctx context.Context, c store.CanaryRelease, svc store.DesiredService) string {
	if c.CommitSHA != "" {
		if svc.Image != c.BaseImage {
			return canaryBaseMovedMsg
		}
		svc.ImageIDRef = ""
	}
	return rt.imageUpdateSkipReason(ctx, svc)
}

// checkCanaryImage makes sure the tag of a locally built canary still names the image that took traffic.
func (rt *Router) checkCanaryImage(ctx context.Context, c store.CanaryRelease) error {
	if c.CommitSHA == "" {
		return nil
	}
	clone, err := rt.apps.GetDesiredService(ctx, c.CanaryService)
	if err != nil {
		return fmt.Errorf("load canary: %w", err)
	}
	insp, ok := rt.imageResolver.(docker.ImageInspector)
	if !ok || clone.ImageID == "" {
		return nil
	}
	id, err := insp.InspectImageID(ctx, c.Image)
	if err != nil {
		return fmt.Errorf("inspect canary image: %w", err)
	}
	if id != clone.ImageID {
		return canaryRefusedError("the canary's image was built again since it started; abort it and start a new one")
	}
	return nil
}
