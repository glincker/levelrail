package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

const releaseRunWithdrawn = "the release group run it belongs to was closed"

// afterReleaseBuild holds every built member to the deploy gates, then files approvals or rolls
// out. It returns the final status of a run that stops here, or empty when it goes on.
func (rt *Router) afterReleaseBuild(ctx, base context.Context, s releaseGroupStore, g store.ReleaseGroup, run *store.ReleaseGroupRun, steps []deploy.GroupStep, actor ApprovalActor) string {
	// ref: 6086a9e4ec1c
	fail := func(i int, reason string) string {
		for j := range steps {
			steps[j].Status = deploy.GroupSkipped
		}
		steps[i].Status, steps[i].Error = deploy.GroupFailed, reason
		return deploy.GroupRunFailed
	}
	needsApproval := slices.ContainsFunc(steps, func(st deploy.GroupStep) bool { return st.NeedsApproval })
	for i := range steps {
		st := &steps[i]
		// The run waits for a person, and a tag can move meanwhile.
		if needsApproval && st.Ref == "" {
			if err := rt.pinReleaseImage(base, st); err != nil {
				return fail(i, err.Error())
			}
		}
		previous, refusal, err := rt.releaseGroupPreflight(base, st.App, st.Image, st.NeedsApproval)
		if err != nil {
			return fail(i, "it could not be checked: "+err.Error())
		}
		if refusal != "" {
			return fail(i, refusal)
		}
		if previous != st.Previous {
			return fail(i, "it was deployed again while the run was building")
		}
	}
	filed, status := rt.settleReleaseBuild(ctx, base, s, g, run, steps, actor, needsApproval, fail)
	// Channels can be slow, and the lock settleReleaseBuild held covers every group.
	for _, a := range filed {
		rt.notifyApprovalRequested(base, a)
	}
	return status
}

// settleReleaseBuild moves a checked run on under the lock. It returns the approvals it filed,
// which nobody was told about yet, and the status of a run that ends here.
func (rt *Router) settleReleaseBuild(ctx, base context.Context, s releaseGroupStore, g store.ReleaseGroup, run *store.ReleaseGroupRun, steps []deploy.GroupStep,
	actor ApprovalActor, needsApproval bool, fail func(int, string) string) ([]store.DeployApproval, string) {
	// Cancel takes the same lock, so it lands before this point or sees the run's next state.
	releaseGroupStart.Lock()
	defer releaseGroupStart.Unlock()
	if ctx.Err() != nil {
		return nil, deploy.GroupRunCancelled
	}
	if !needsApproval {
		run.Status = deploy.GroupRunRunning
		if err := rt.saveReleaseRun(base, s, run, steps); err != nil {
			return nil, fail(0, err.Error())
		}
		rt.rolloutReleaseGroup(base, s, g, *run, steps, false)
		return nil, ""
	}
	var filed []store.DeployApproval
	// A decision waits on the lock, so it cannot find the run still building.
	for i := range steps {
		st := &steps[i]
		svc, err := rt.apps.GetDesiredService(base, st.App)
		if err != nil {
			rt.withdrawReleaseApprovals(base, run.ID)
			return nil, fail(i, "load app: "+err.Error())
		}
		st.Rev = svc.Rev
		st.Warnings = rt.releaseMigrationNote(base, *svc, st.Image)
		st.PreviousCommit = rt.commitOfImage(base, st.App, st.Previous)
		if !st.NeedsApproval {
			continue
		}
		env, _, err := rt.scheduledDeployEnvironment(base, *svc)
		if err == nil {
			var a store.DeployApproval
			a, err = rt.fileDeployApproval(base, actor.Type, actor.ID, actor.Name, env, st.App, "", store.DeployApprovalActionReleaseGroup, st.Image,
				deployApprovalOptions{batchID: run.ID, silent: true})
			st.ApprovalID = a.ID
			filed = append(filed, a)
		}
		if err != nil {
			rt.withdrawReleaseApprovals(base, run.ID)
			return nil, fail(i, "approval could not be requested: "+err.Error())
		}
	}
	run.Status = deploy.GroupRunWaiting
	if err := rt.saveReleaseRun(base, s, run, steps); err != nil {
		rt.withdrawReleaseApprovals(base, run.ID)
		return nil, fail(0, err.Error())
	}
	return filed, ""
}

// pinReleaseImage replaces a tag with its digest, so what is approved is what ships. An image that
// exists only on this server has no digest: its image ID is kept and checked again before the deploy.
func (rt *Router) pinReleaseImage(ctx context.Context, st *deploy.GroupStep) error {
	res, err := rt.resolveReleaseImage(ctx, st.App, st.Image)
	if err != nil {
		return err
	}
	if docker.ImageDigestOf(res.Image) == "" && res.LocalID == "" {
		return errors.New("its image tag could not be resolved to a digest, give the image by digest")
	}
	st.Image, st.ImageID = res.Image, res.LocalID
	return nil
}

func (rt *Router) resolveReleaseImage(ctx context.Context, app, image string) (deploy.ImageResolution, error) {
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		return deploy.ImageResolution{}, fmt.Errorf("load app: %w", err)
	}
	return deploy.ResolveImage(ctx, rt.imageResolver, image, rt.imageTrigger(ctx, *svc, false, "release group").AuthFor(ctx, image), false)
}

// releaseImageUnchanged refuses an approved image member whose local tag now names other content.
func (rt *Router) releaseImageUnchanged(ctx context.Context, st deploy.GroupStep) error {
	if st.Rev == 0 || st.Ref != "" || docker.ImageDigestOf(st.Image) != "" {
		return nil
	}
	res, err := rt.resolveReleaseImage(ctx, st.App, st.Image)
	if err != nil {
		return err
	}
	if st.ImageID == "" || res.LocalID != st.ImageID {
		return errors.New("its image tag now names other content than was approved, start a new run")
	}
	return nil
}

func (rt *Router) releaseMigrationNote(ctx context.Context, svc store.DesiredService, image string) string {
	svc.Image = image
	note, refusal, err := rt.migrationLintVerdict(ctx, svc)
	if err != nil || refusal != "" {
		return "the migration safety check could not pass, see the app's deploy checks"
	}
	return note
}

// commitOfImage is the commit of the newest successful deploy of image, empty when unknown.
func (rt *Router) commitOfImage(ctx context.Context, app, image string) (commit string) {
	if err := rt.walkDeployAttempts(ctx, app, func(a store.DeployAttempt) bool {
		if a.Image == image && a.Status == store.DeployAttemptStatusSucceeded {
			commit = a.CommitSHA
			return true
		}
		return false
	}); err != nil {
		rt.logger.Warn("api: release group: previous commit", slog.String("name", app), slog.String("error", err.Error()))
	}
	return commit
}

// applyReleaseGroupApproval marks one member approved and rolls the run out once all are.
func (rt *Router) applyReleaseGroupApproval(ctx context.Context, a store.DeployApproval) (deployApprovalDecisionResponse, error) {
	refuse := func(reason string) (deployApprovalDecisionResponse, error) {
		return deployApprovalDecisionResponse{}, &deployApprovalDecisionError{http.StatusConflict, reason}
	}
	s, ok := rt.gitSources.(releaseGroupStore)
	if !ok {
		return refuse("release groups are not configured on this control plane")
	}
	svc, err := rt.apps.GetDesiredService(ctx, a.ServiceName)
	if err != nil {
		return deployApprovalDecisionResponse{}, err
	}
	releaseGroupStart.Lock()
	defer releaseGroupStart.Unlock()
	run, err := s.GetReleaseGroupRunByID(ctx, a.BatchID)
	if err != nil {
		return deployApprovalDecisionResponse{}, err
	}
	if run == nil || run.Status != deploy.GroupRunWaiting {
		return refuse("the release group run is no longer waiting for approval")
	}
	steps := toReleaseGroupRun(*run).Steps
	i := slices.IndexFunc(steps, func(st deploy.GroupStep) bool { return st.ApprovalID == a.ID })
	if i < 0 || steps[i].App != a.ServiceName || steps[i].Image != a.Image {
		return refuse("this approval does not match the run")
	}
	if svc.Rev != steps[i].Rev {
		return refuse(a.ServiceName + " was edited after approval was asked, cancel the run and start a new one")
	}
	groups, err := s.ListReleaseGroups(ctx)
	if err != nil {
		return deployApprovalDecisionResponse{}, err
	}
	gi := slices.IndexFunc(groups, func(g store.ReleaseGroup) bool { return g.Name == run.Group })
	if gi < 0 {
		return refuse("the release group no longer exists")
	}
	steps[i].Approved = true
	ready := !slices.ContainsFunc(steps, func(st deploy.GroupStep) bool { return st.NeedsApproval && !st.Approved })
	if ready {
		run.Status = deploy.GroupRunRunning
	}
	if err := rt.saveReleaseRun(ctx, s, run, steps); err != nil {
		return deployApprovalDecisionResponse{}, err
	}
	if ready {
		rt.rolloutReleaseGroup(context.WithoutCancel(ctx), s, groups[gi], *run, steps, false)
	}
	return deployApprovalDecisionResponse{App: toAppResource(*svc)}, nil
}

// closeWaitingReleaseRun ends a run whose approval was rejected or expired.
func (rt *Router) closeWaitingReleaseRun(ctx context.Context, a store.DeployApproval, reason string) {
	s, ok := rt.gitSources.(releaseGroupStore)
	if !ok {
		return
	}
	status := deploy.GroupRunCancelled
	if a.Status == store.DeployApprovalStatusExpired {
		status = deploy.GroupRunExpired
	}
	releaseGroupStart.Lock()
	defer releaseGroupStart.Unlock()
	run, err := s.GetReleaseGroupRunByID(ctx, a.BatchID)
	if err != nil {
		rt.logger.Warn("api: release group: load run of approval", slog.String("id", a.ID), slog.String("error", err.Error()))
		return
	}
	if run != nil && run.Status == deploy.GroupRunWaiting {
		// A failure is logged, and the run cannot go on without this approval.
		_ = rt.finishWaitingRun(ctx, s, run, status, a.ServiceName+": "+reason)
	}
}

// finishWaitingRun closes a waiting run and its open approvals; the caller holds releaseGroupStart.
// A run whose end cannot be saved stays as it was.
func (rt *Router) finishWaitingRun(ctx context.Context, s releaseGroupStore, run *store.ReleaseGroupRun, status, reason string) error {
	steps := toReleaseGroupRun(*run).Steps
	for i := range steps {
		steps[i].Status, steps[i].Error = deploy.GroupSkipped, ""
	}
	if len(steps) > 0 {
		steps[0].Error = reason
	}
	run.Status, run.FinishedAt = status, time.Now()
	if err := rt.saveReleaseRun(ctx, s, run, steps); err != nil {
		return err
	}
	rt.withdrawReleaseApprovals(ctx, run.ID)
	return nil
}

func (rt *Router) withdrawReleaseApprovals(ctx context.Context, runID string) {
	pending, err := rt.deployApprovals.ListDeployApprovals(ctx, store.DeployApprovalStatusPending, "")
	if err != nil {
		rt.logger.Warn("api: release group: list approvals", slog.String("run", runID), slog.String("error", err.Error()))
		return
	}
	now := store.FormatAuditTime(time.Now())
	for _, a := range pending {
		if a.Action != store.DeployApprovalActionReleaseGroup || a.BatchID != runID {
			continue
		}
		if _, err := rt.deployApprovals.DecideDeployApproval(ctx, a.ID, store.DeployApprovalStatusRejected, "system", "system", "system", releaseRunWithdrawn, now); err != nil {
			rt.logger.Warn("api: release group: withdraw approval", slog.String("id", a.ID), slog.String("error", err.Error()))
		}
	}
}

// handleGetReleaseGroupRun returns one release group run and the state of each app in it.
func (rt *Router) handleGetReleaseGroupRun(w http.ResponseWriter, r *http.Request) {
	s, g, ok := rt.releaseGroup(w, r, AbilityRead)
	if !ok {
		return
	}
	run, ok := rt.releaseGroupRun(w, r, s, g, AbilityRead)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, toReleaseGroupRun(*run))
}

// handleCancelReleaseGroupRun stops a run that has not started rolling out.
func (rt *Router) handleCancelReleaseGroupRun(w http.ResponseWriter, r *http.Request) {
	s, g, ok := rt.releaseGroup(w, r, AbilityDeploy)
	if !ok {
		return
	}
	releaseGroupStart.Lock()
	defer releaseGroupStart.Unlock()
	run, ok := rt.releaseGroupRun(w, r, s, g, AbilityDeploy)
	if !ok {
		return
	}
	switch run.Status {
	case deploy.GroupRunBuilding:
		v, ok := releaseBuilds.Load(run.ID)
		cancel, isFunc := v.(context.CancelFunc)
		if !ok || !isFunc {
			writeError(w, http.StatusConflict, "this build is already ending")
			return
		}
		cancel()
	case deploy.GroupRunWaiting:
		if err := rt.finishWaitingRun(context.WithoutCancel(r.Context()), s, run, deploy.GroupRunCancelled, "cancelled by "+rt.actorLabel(r)); err != nil {
			rt.internalError(w, "api: release group: cancel run", err)
			return
		}
	default:
		writeError(w, http.StatusConflict, "only a building or waiting run can be cancelled, roll back a finished one instead")
		return
	}
	writeJSON(w, http.StatusAccepted, toReleaseGroupRun(*run))
}
