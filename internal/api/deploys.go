package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"github.com/glincker/levelrail/internal/cdn"
	"github.com/glincker/levelrail/internal/release"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/distribution/reference"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/deploysafety"
	"github.com/glincker/levelrail/internal/deploytrace"
	"github.com/glincker/levelrail/internal/diskguard"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// applicationControllerName mirrors
// internal/reconcile/application.Controller.Name()'s "application/" +
// serviceName convention. Duplicated as a plain string format here
// rather than imported, because importing that package would pull
// internal/docker's whole runtime dependency into internal/api just for
// one string format; if that naming convention ever changes, both call
// sites need updating together.
func applicationControllerName(appName string) string {
	return "application/" + appName
}

type deployTriggerRequest struct {
	// Message says why, kept as the deploy's note.
	Message string `json:"message,omitempty"`
	Image   string `json:"image"`
	Confirm bool   `json:"confirm,omitempty"`
	// Pull re-resolves the tag against the registry and fails rather than
	// deploying a cached image when the registry is unreachable.
	Pull bool `json:"pull,omitempty"`
	// Rollback refuses an image that was never a previous deploy of this app
	// at trigger time instead of failing later at pull time.
	Rollback bool `json:"rollback,omitempty"`
	// RerunOf is the deploy attempt of this app that this deploy retries.
	RerunOf string `json:"rerun_of,omitempty"`
	// ReleaseID deploys this release of the app, by its digest pinned ref.
	ReleaseID string `json:"release_id,omitempty"`
	// QueueWhileOffline lets the deploy wait for an offline node instead of refusing it. Nothing is
	// changed until the node is back; a rollback is saved at once as a pending attempt.
	QueueWhileOffline bool `json:"queue_while_offline,omitempty"`
	freezeOverride
	policyOverride
	// releaseID is set by a rollback while bindings are authoritative, after
	// the ownership check on ReleaseID; it is never read from the body.
	releaseID string
	// hookHash is the registry webhook URL hash of a push deploy, so one that waits is checked against it again.
	hookHash string
	// contractDone records a warn-mode env contract finding; it runs only once the restore really happened.
	contractDone func()
	// release drops the caller's app lock once the desired row is saved, before notifications.
	release func()
	// imageWarning carries an unverified-image note into the response.
	imageWarning string
	// bindingReason overrides the history reason for a release deploy.
	bindingReason string
	// keepConfig records a rollback that keeps current settings, so a held one stays that way on approval.
	keepConfig bool
}

func (r deployTriggerRequest) bindingReasonOr(def string) string {
	if r.bindingReason != "" {
		return r.bindingReason
	}
	return def
}

// deployTriggerResult is POST .../deploys and POST .../promote's shared
// response shape. *appResource is embedded anonymously so the common
// case (no protected environment, or one applied immediately) still
// marshals as a flat app object exactly like before this type existed;
// PendingApproval is only ever set instead, when the target environment
// is protected and the request was accepted as a pending approval rather
// than applied (requestDeployApproval, deploy_approvals.go). A nil
// embedded pointer contributes no keys, so the two shapes never overlap
// on the wire.
type deployTriggerResult struct {
	*appResource
	PendingApproval *deployApprovalResource `json:"pending_approval,omitempty"`
	// Scheduled is set instead of an app when a promotion was accepted for a later run_at.
	Scheduled *scheduledDeployResource `json:"scheduled,omitempty"`
	// WaitingForNode is set next to the unchanged app when the deploy waits for its offline node;
	// DeployID is then the held attempt, which can be canceled like any deploy.
	WaitingForNode *nodeWaitResource `json:"waiting_for_node,omitempty"`
	// DeployID is the attempt this trigger created, so a waiter follows it
	// rather than whichever deploy is newest.
	DeployID string `json:"deploy_id,omitempty"`
	// CDNWarning is set when a publish, deploy or rollback could not purge the
	// CDN cache. The publish itself succeeded.
	CDNWarning string `json:"cdn_warning,omitempty"`
	// Warning says the new image could not be verified; the deploy goes ahead anyway.
	Warning string `json:"warning,omitempty"`
	// Serving is "live" or "pending" for a Pages promote or rollback: whether the ingress
	// already serves the new files when the call returns.
	Serving string `json:"serving,omitempty"`
}

// handleTriggerDeploy handles POST /api/v1/apps/{name}/deploys. It
// points the app's desired image at a new tag; the application
// controller's next reconcile (once main.go wires one for this app, see
// router.go's package doc comment) is what actually creates a container
// from it. This is exactly the mechanism used for
// rollback ("pointing desired.Image back at an older tag and
// reconciling converges to it the same way any other redeploy does"),
// run forward with a newer tag instead of an older one. The build that
// produces that tag (1.4/1.5) is not this endpoint's job.
//
// If name is tagged with a protected environment, confirm: true is
// required just to be accepted at all (checkEnvironmentProtection,
// environments.go); once accepted, the deploy itself does not apply yet,
// it becomes a pending deploy_approvals row a different, sufficiently
// privileged user must approve (deploy_approvals.go) before this same
// image tag actually reaches executeConfirmedDeploy below.
func (rt *Router) handleTriggerDeploy(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	existing, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: trigger deploy: load app failed", err, slog.String("name", name))
		return
	}

	var req deployTriggerRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.ReleaseID != "" {
		rel, ok := rt.requestedRelease(w, r, name, req.ReleaseID)
		if !ok {
			return
		}
		req.Image, req.releaseID = rel.ImageRef, rel.ID
		req.bindingReason = release.ReasonDeploy
		if req.Rollback {
			req.bindingReason = bindingReasonRollback
		}
	}
	if req.Image == "" {
		writeError(w, http.StatusBadRequest, "image is required")
		return
	}
	if err := validateImageReference(req.Image); err != nil {
		writeCodedError(w, http.StatusBadRequest, errCodeInvalidImageRef, "image: "+err.Error())
		return
	}

	if status, msg := rt.validateRerunOf(r.Context(), name, req.RerunOf); status != 0 {
		writeError(w, status, msg)
		return
	}

	// A release ref is digest pinned and already owned, so the history check is moot.
	if req.Rollback && req.ReleaseID == "" && !rt.checkRollbackTarget(w, r, *existing, req.Image) {
		return
	}

	if req.Rollback {
		if why := rt.rollbackNamedArch(r.Context(), name, req.Image); why != "" {
			writeError(w, http.StatusConflict, why)
			return
		}
	}

	// A checked rollback restores what already ran; anything else is the caller's pick.
	knownImage := req.Rollback && req.ReleaseID == ""
	if rt.refuseBindMountRun(w, r, existing.BindMounts, !knownImage && req.Image != existing.Image) {
		return
	}

	// A redeploy stores tag@digest, so pull must drop a pin the server added or the tag never moves.
	if req.Pull && !req.Rollback && req.ReleaseID == "" && req.RerunOf == "" && !req.QueueWhileOffline &&
		req.Image == existing.Image && docker.ImageDigestOf(req.Image) != "" {
		if rt.pinnedFromTag(r.Context(), name, req.Image) {
			req.Image = docker.UnpinImageRef(req.Image)
		} else {
			req.imageWarning = "this image is pinned to a digest, so the same content was redeployed"
		}
	}

	target := *existing
	if req.Rollback {
		target = rt.withRollbackProcesses(r.Context(), target, "", req.Image)
	}
	// Rollbacks and releases restore known images, so only a newly named one is checked.
	if !req.Rollback && req.ReleaseID == "" && req.Image != existing.Image {
		if st, msg := rt.checkRunImage(r.Context(), name, req.Image); st != 0 {
			writeError(w, st, msg)
			return
		}
		warning, ok := rt.admitDeployImage(w, r, *existing, req.Image)
		if !ok {
			return
		}
		req.imageWarning = warning
	}
	rt.applyDeploy(w, r, target, req, "")
}

const errCodeInvalidImageRef = "invalid_image_reference"

// pinnedFromTag reports whether the server resolved ref from a tag since the app last switched to it.
// A digest the operator named, or one returned to by rollback, stays pinned.
func (rt *Router) pinnedFromTag(ctx context.Context, name, ref string) bool {
	if rt.deployAttempts == nil {
		return false
	}
	pinned := false
	err := rt.walkDeployAttempts(ctx, name, func(a store.DeployAttempt) bool {
		if a.Image != ref {
			return true
		}
		pinned = a.DigestReason == store.DigestReasonResolved || a.DigestReason == store.DigestReasonPullFailedUsingCached
		return pinned
	})
	if err != nil {
		rt.logger.Warn("api: redeploy: list deploy attempts failed, digest kept", slog.String("name", name), slog.String("error", err.Error()))
		return false
	}
	return pinned
}

// validateImageReference rejects an image that Docker could never pull, so the
// mistake surfaces at trigger time instead of as a failed deploy later.
func validateImageReference(image string) error {
	if _, err := reference.ParseNormalizedNamed(image); err != nil {
		return fmt.Errorf("%q is not a valid image reference (expected name[:tag] or name@sha256:digest, repository names are lowercase)", image)
	}
	return nil
}

// applyDeploy runs a deploy request through the freeze gate and the
// protected-environment gate, then applies it. rollbackTo, when set, marks
// the attempt as a rollback to that deploy.
func (rt *Router) applyDeploy(w http.ResponseWriter, r *http.Request, existing store.DesiredService, req deployTriggerRequest, rollbackTo string) {
	name := existing.Name
	if refuseBuildOnly(w, existing) {
		return
	}
	isRollback := rollbackTo != "" || req.Rollback
	var msgOK bool
	if r, msgOK = rt.withDeployMessage(w, r, req.Message); !msgOK {
		return
	}
	if rt.refuseOfflineNode(r.Context(), w, existing, req.QueueWhileOffline && (isRollback || rt.deploySafety != nil)) {
		return
	}
	offline, err := rt.offlineNodeFor(r.Context(), existing)
	if err != nil {
		rt.writeNodeUnreadable(w, name, err)
		return
	}
	var waitNode *store.Node
	if req.QueueWhileOffline && !isRollback {
		waitNode = offline
	}
	if waitNode != nil && (req.Override || req.PolicyOverride) {
		writeError(w, http.StatusBadRequest, overrideWhileWaitingMessage)
		return
	}
	note, ok := rt.freezeGate(w, r, name, req.freezeOverride)
	if !ok {
		return
	}
	// Rollbacks skip guardrails: restoring a known state must never be blocked.
	if rollbackTo == "" && (rt.refuseLowDisk(w, diskguard.OpPull) || rt.refuseNodeCritical(r.Context(), w, existing, req.Image, store.DeployAttemptSourceImage)) {
		return
	}
	if rollbackTo == "" {
		candidate := existing
		if req.Image != "" {
			candidate.Image = req.Image
		}
		policyNote, pok := rt.policyGate(w, r, candidate, req.policyOverride)
		if !pok {
			return
		}
		note = strings.TrimSpace(note + " " + policyNote)
	}
	if rollbackTo == "" && !req.Rollback && req.contractDone == nil {
		done, cok := rt.envContractDeployGuard(w, r, &existing, true)
		if !cok {
			return
		}
		req.contractDone = done
	}
	// Only a rollback to a deploy id is known to restore old content; a named image has to prove it.
	trustedRollback := rollbackTo != ""
	if rollbackTo == "" && req.Rollback {
		rollbackTo = req.Image
	}
	if rollbackTo != "" {
		note = strings.TrimSpace(note + " " + rollbackNote(rollbackTo, req.keepConfig))
	}

	// Observed live: a rollback issued while a manual build was still
	// running wrote its own desired state immediately, then the build's
	// own deploy finished moments later and silently clobbered it, with
	// no sign to the operator that the rollback never stuck. Same guard
	// handleTriggerBuild already applies against itself (builds.go), now
	// also checked here so a plain image deploy or rollback can't race a
	// build the same way.
	if rt.hasRunningDeployAttempt(r.Context(), name) {
		writeError(w, http.StatusConflict, "a deploy for this app is already running")
		return
	}

	lintNote := ""
	if rollbackTo == "" {
		var lintOK bool
		if lintNote, lintOK = rt.migrationLintGate(w, r, existing); !lintOK {
			return
		}
	}

	env, protected, ok := rt.checkEnvironmentProtection(r.Context(), w, existing.EnvironmentID, req.Confirm)
	if !ok {
		return
	}
	if !protected && rt.riskyDeployGate(r.Context(), env) {
		protected = true
	}
	// Before the approval request: it is filed when the node is back, against the rules of that moment.
	if waitNode != nil {
		rt.holdDeployForNode(w, r, existing, req, waitNode, lintNote)
		return
	}
	if protected {
		approval, ok := rt.requestDeployApproval(w, r, env, existing.Name, "", store.DeployApprovalActionDeploy, req.Image, deployApprovalOptions{freezeOverride: note, pull: req.Pull, releaseID: req.releaseID})
		if !ok {
			return
		}
		if req.contractDone != nil && rollbackTo == "" {
			req.contractDone()
		}
		// The approval note decides freeze overrides, so the warning goes on the app timeline instead.
		if lintNote != "" {
			rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventMigrationCheck, Title: "Migration safety warning", Detail: lintNote})
		}
		writeJSON(w, http.StatusAccepted, deployTriggerResult{PendingApproval: &approval, Warning: rt.deployWarning(r.Context(), name, "", req.imageWarning)})
		return
	}

	if req.QueueWhileOffline && isRollback && offline != nil {
		if st, msg := rt.enforceImageSignatureFor(r.Context(), name, req.Image); st != 0 {
			writeError(w, st, msg)
			return
		}
		finishSnapshot := func(context.Context, string) {}
		if !trustedRollback && !rt.ranBefore(r.Context(), name, docker.ImageDigestOf(req.Image)) {
			var err error
			if finishSnapshot, err = rt.BeforeRelease(r.Context(), name, ""); err != nil {
				rt.writeSnapshotError(w, err, name)
				return
			}
		}
		updated, err := rt.setDesiredImage(r.Context(), existing, req.Image)
		if err != nil {
			finishSnapshot(r.Context(), "")
			if msg, ok := deployRefusal(err); ok {
				writeError(w, http.StatusConflict, msg)
				return
			}
			rt.internalError(w, "api: queue deploy for offline node failed", err, slog.String("name", name))
			return
		}
		pendingID := rt.recordPendingAttempt(r.Context(), updated, req.Image, store.DeployAttemptSourceImage)
		finishSnapshot(r.Context(), pendingID)
		res := toAppResource(updated)
		rt.attachSecretPolicy(r.Context(), &res, updated)
		writeJSON(w, http.StatusAccepted, deployTriggerResult{appResource: &res, Warning: rt.deployWarning(r.Context(), name, pendingID, req.imageWarning)})
		return
	}

	note = strings.TrimSpace(note + " " + lintNote)

	undo, err := rt.retargetBinding(r.Context(), existing, req.releaseID, req.bindingReasonOr(bindingReasonRollback), rt.actorLabel(r), "")
	if err != nil {
		rt.internalError(w, "api: rollback: retarget binding failed", err, slog.String("name", name))
		return
	}
	var attemptID string
	updated, err := rt.executeConfirmedDeploy(r.Context(), existing, req.Image, confirmedDeployOptions{pull: req.Pull, reason: note, rerunOf: req.RerunOf, attemptID: &attemptID, release: req.release, rollback: trustedRollback, claimedRollback: rollbackTo != ""})
	if err != nil {
		undo()
		rt.logger.Error("api: trigger deploy failed", slog.String("error", err.Error()), slog.String("name", name))
		if errors.Is(err, docker.ErrImageNotFound) {
			writeError(w, http.StatusUnprocessableEntity, "image pull failed: "+err.Error())
			return
		}
		if errors.Is(err, store.ErrDesiredImageRefused) {
			writeError(w, http.StatusForbidden, imageRefusedMessage)
			return
		}
		if msg, ok := deployRefusal(err); ok {
			writeError(w, http.StatusConflict, msg)
			return
		}
		if req.Pull {
			writeError(w, http.StatusBadGateway, "could not resolve the image from its registry; retry without pull to use the cached image")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	if req.contractDone != nil {
		req.contractDone()
	}
	if rollbackTo != "" {
		rt.recordOperatorRollback(r.Context(), name)
	}
	res := toAppResource(updated)
	rt.attachSecretPolicy(r.Context(), &res, updated)
	trigger := cdn.TriggerDeploy
	if rollbackTo != "" {
		trigger = cdn.TriggerRollback
	}
	// Purged on accept so the edge stops serving the old release's pages as the swap starts.
	writeJSON(w, http.StatusAccepted, deployTriggerResult{appResource: &res, DeployID: attemptID, CDNWarning: rt.deployPurgeWarning(r.Context(), name, trigger), Warning: rt.deployWarning(r.Context(), name, attemptID, req.imageWarning)})
}

// recordOperatorRollback marks the newest attempt as an operator's choice so
// the timeline shows it and a later crash of the superseded release cannot
// override it.
func (rt *Router) recordOperatorRollback(ctx context.Context, name string) {
	if rt.deployGate == nil {
		return
	}
	latest, ok, err := rt.latestAttempt(ctx, name)
	if err != nil || !ok {
		return
	}
	if err := rt.deployGate.RecordGateEvent(ctx, store.DeployGateEvent{
		DeployAttemptID: latest.ID, ServiceName: name, Phase: deploysafety.PhaseRollback, Status: deploysafety.StatusInfo,
		Reason: deploysafety.ReasonOperatorRollback, Message: "operator rollback accepted, automatic rollback will not override it", At: time.Now(),
	}); err != nil {
		rt.logger.Warn("api: record operator rollback failed", slog.String("name", name), slog.String("error", err.Error()))
	}
}

// executeConfirmedDeploy runs the actual desired-state change a deploy
// trigger makes, once any protected-environment gate has already passed
// (either there was none, or a deploy approval for it was just
// approved, see handleApproveDeployApproval in deploy_approvals.go): the
// exact save+record+nudge path internal/alerting's crashloop
// auto-rollback (MaybeAutoRollback) also drives, so a manual deploy, an
// approved one, and an automatic rollback all converge through identical
// code, never three divergent ones.
// confirmedDeployOptions carries a manual deploy's pull and freeze
// override choices into executeConfirmedDeploy.
type confirmedDeployOptions struct {
	// release, when set, runs once the deploy has saved, so slow follow-up work holds no app lock.
	release func()
	pull    bool
	reason  string
	// rerunOf is the validated attempt this deploy retries, empty if none.
	rerunOf string
	// source overrides the attempt trigger; empty keeps the image default.
	source string
	// attemptID, when set, receives the id of the attempt the deploy saved.
	attemptID *string
	// rollback marks a return to a known release, which no snapshot may block.
	rollback bool
	// claimedRollback is a rollback to an image the caller named; only content that ran before is exempt.
	claimedRollback bool
	// beforeSave runs right before the image is saved; an error stops the deploy.
	beforeSave func(ctx context.Context) error
}

// ranBefore reports whether digest is the content of a succeeded deploy of the app.
func (rt *Router) ranBefore(ctx context.Context, name, digest string) bool {
	if digest == "" || rt.deployAttempts == nil {
		return false
	}
	ran := false
	err := rt.walkDeployAttempts(ctx, name, func(a store.DeployAttempt) bool {
		ran = deploy.SucceededDigest([]store.DeployAttempt{a}, digest)
		return ran
	})
	if err != nil {
		rt.logger.Warn("api: rollback: list deploy attempts failed, snapshot kept", slog.String("name", name), slog.String("error", err.Error()))
		return false
	}
	return ran
}

func (rt *Router) executeConfirmedDeploy(ctx context.Context, existing store.DesiredService, image string, opts confirmedDeployOptions) (store.DesiredService, error) {
	if err := rt.appLockError(ctx, existing.Name); err != nil {
		return store.DesiredService{}, err
	}
	// A rollback is the way out of a bad release, so no gate may hold it.
	var gate *gateAnswer
	if !opts.rollback && !opts.claimedRollback {
		if err := rt.blockNodeDeploy(ctx, existing, image, cmp.Or(opts.source, store.DeployAttemptSourceImage)); err != nil {
			return store.DesiredService{}, err
		}
		var err error
		if gate, err = rt.askExternalGate(ctx, existing.Name, "", image, ""); err != nil {
			return store.DesiredService{}, err
		}
	}
	// Read before Deploy, which records its own newest attempt.
	recreate := rt.redeployNeedsRecreate(ctx, existing)
	held, err := rt.matchingCopy(ctx, existing)
	if err != nil {
		return store.DesiredService{}, fmt.Errorf("deploy: check released settings of %q: %w", existing.Name, err)
	}
	trigger := rt.imageTrigger(ctx, existing, opts.pull, opts.reason)
	trigger.RerunOf, trigger.Rollback, trigger.BeforeSave = opts.rerunOf, opts.rollback, opts.beforeSave
	if opts.claimedRollback {
		trigger.KnownGood = func(ctx context.Context, digest string) bool { return rt.ranBefore(ctx, existing.Name, digest) }
	}
	// The gate was asked before the attempt existed, so its timeline step is written afterwards.
	attemptID := opts.attemptID
	if attemptID == nil && gate != nil {
		attemptID = new(string)
	}
	if attemptID != nil {
		trigger.Store = attemptRecordingStore{deployTriggerImageStore{rt}, attemptID}
	}
	if opts.source != "" {
		trigger.Source = opts.source
	}
	updated, err := trigger.Deploy(ctx, existing, image)
	if gate != nil && attemptID != nil {
		rt.traceExternalGate(ctx, *attemptID, *gate)
	}
	if err != nil {
		return store.DesiredService{}, err
	}
	restart := rt.apps.RestartService
	// A stopped app whose copy already holds what was approved keeps it, so a later edit still waits.
	if updated.Image == existing.Image && updated.Suspended && held != nil && !existing.EnvDirty {
		same, err := rt.releaseUnchanged(ctx, updated)
		if err != nil {
			return store.DesiredService{}, fmt.Errorf("deploy: compare %q with its last release: %w", existing.Name, err)
		}
		if same {
			restart = rt.restartKeepingPending
		}
	}
	// Same image means the same container name, so an exited container would be
	// restarted with its old env behind the crash backoff. Recreate only when
	// the app is broken or its env changed; a healthy unchanged app is left alone.
	if updated.Image == existing.Image && recreate {
		// Hashed before the restart, so a change made meanwhile never counts as applied.
		mark := rt.newRecreateMark(ctx, updated)
		if err := restart(ctx, existing.Name); err != nil {
			return store.DesiredService{}, fmt.Errorf("deploy: recreate %q for redeploy: %w", existing.Name, err)
		}
		if fresh, err := rt.apps.GetDesiredService(ctx, existing.Name); err == nil {
			updated = *fresh
			mark.nonce = fresh.RestartNonce
			rt.recreates.Store(existing.Name, mark)
		}
	}
	if opts.release != nil {
		opts.release()
	}
	return updated, nil
}

// deployTriggerImageStore adapts rt.apps and rt.deployAttempts, two
// separately-typed Router fields, to the single deploy.ImageDeployStore
// surface deploy.TriggerImageDeploy needs: Go interfaces don't compose
// across two independent fields without an adapter like this one.
type deployTriggerImageStore struct{ rt *Router }

func (s deployTriggerImageStore) SaveDesiredService(ctx context.Context, svc store.DesiredService) error {
	return s.rt.apps.SaveDesiredService(ctx, svc)
}

// GetDesiredService lets ImageTrigger re-read the row when its revision-checked save loses a race.
func (s deployTriggerImageStore) GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error) {
	return s.rt.apps.GetDesiredService(ctx, name)
}

func (s deployTriggerImageStore) GetServiceProcesses(ctx context.Context, name string) (map[string]spec.Process, error) {
	if ps, ok := s.rt.apps.(processAPIStore); ok {
		return ps.GetServiceProcesses(ctx, name)
	}
	return nil, nil
}

// IsPreviewService lets a rollback keep a preview's workers stopped.
func (s deployTriggerImageStore) IsPreviewService(ctx context.Context, name string) (bool, error) {
	if ps, ok := s.rt.apps.(processAPIStore); ok {
		return ps.IsPreviewService(ctx, name)
	}
	return false, errors.New("processes are not available")
}

func (s deployTriggerImageStore) SaveDeployAttempt(ctx context.Context, a store.DeployAttempt) error {
	return s.rt.deployAttempts.SaveDeployAttempt(ctx, a)
}

// attemptRecordingStore remembers the id of the attempt it saved, so the
// trigger response names it. A failed save leaves the id empty.
type attemptRecordingStore struct {
	deployTriggerImageStore
	savedID *string
}

func (s attemptRecordingStore) SaveDeployAttempt(ctx context.Context, a store.DeployAttempt) error {
	if err := s.deployTriggerImageStore.SaveDeployAttempt(ctx, a); err != nil {
		return err
	}
	*s.savedID = a.ID
	return nil
}

// SaveDeployTraceStep lets deploy.ImageTrigger write its trace through the
// same store the attempt lives in.
func (s deployTriggerImageStore) SaveDeployTraceStep(ctx context.Context, step store.DeployTraceStep) error {
	sink, ok := s.rt.deployAttempts.(deploytrace.Sink)
	if !ok {
		return nil
	}
	return sink.SaveDeployTraceStep(ctx, step)
}

func (s deployTriggerImageStore) FinishDeployAttempt(ctx context.Context, id, status string, finishedAt time.Time, errMsg string) error {
	return s.rt.deployAttempts.FinishDeployAttempt(ctx, id, status, finishedAt, errMsg)
}

// setAutoRollbackRequest is PUT /api/v1/apps/{name}/auto-rollback's body.
type setAutoRollbackRequest struct {
	Enabled bool `json:"enabled"`
}

// autoRollbackSettingResource is both GET and PUT
// /api/v1/apps/{name}/auto-rollback's response.
type autoRollbackSettingResource struct {
	Enabled bool `json:"enabled"`
}

// handleGetAutoRollback handles GET /api/v1/apps/{name}/auto-rollback:
// the current value of store.DesiredService.AutoRollbackOnCrashloop, so
// the dashboard toggle (and "apps auto-rollback status") has something to
// read on load without waiting for a PUT.
func (rt *Router) handleGetAutoRollback(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get auto-rollback: load app failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, autoRollbackSettingResource{Enabled: svc.AutoRollbackOnCrashloop})
}

// handleSetAutoRollback handles PUT /api/v1/apps/{name}/auto-rollback:
// opts name into (or out of) automatic rollback on a crashloop, the
// per-app switch internal/alerting.MaybeAutoRollback checks before
// rolling back a firing KindCrashloop rule's app. Off by default
// (migrations/0106_service_auto_rollback_on_crashloop.sql), matching
// every other opt-in feature toggle in this codebase.
func (rt *Router) handleSetAutoRollback(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	var req setAutoRollbackRequest
	if !decodeReq(w, r, &req) {
		return
	}

	if err := rt.apps.SetServiceAutoRollbackOnCrashloop(r.Context(), name, req.Enabled); err != nil {
		if errors.Is(err, store.ErrServiceNotFound) {
			writeError(w, http.StatusNotFound, "app not found")
			return
		}
		rt.internalError(w, "api: set auto-rollback failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, autoRollbackSettingResource(req))
}

// validSLOBurnAutoRollbackModes is every store.AutoRollbackSLOBurn* value
// handleSetAutoRollbackSLOBurn accepts.
var validSLOBurnAutoRollbackModes = map[string]bool{
	store.AutoRollbackSLOBurnOff:           true,
	store.AutoRollbackSLOBurnAuto:          true,
	store.AutoRollbackSLOBurnDryRun:        true,
	store.AutoRollbackSLOBurnPauseForHuman: true,
}

// setAutoRollbackSLOBurnRequest is PUT
// /api/v1/apps/{name}/auto-rollback-slo-burn's body.
type setAutoRollbackSLOBurnRequest struct {
	Mode string `json:"mode"`
}

// autoRollbackSLOBurnSettingResource is both GET and PUT
// /api/v1/apps/{name}/auto-rollback-slo-burn's response.
type autoRollbackSLOBurnSettingResource struct {
	Mode string `json:"mode"`
}

// handleGetAutoRollbackSLOBurn handles GET
// /api/v1/apps/{name}/auto-rollback-slo-burn: the current value of
// store.DesiredService.AutoRollbackOnSLOBurn, mirroring
// handleGetAutoRollback's own shape for the crashloop toggle.
func (rt *Router) handleGetAutoRollbackSLOBurn(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get auto-rollback-slo-burn: load app failed", err, slog.String("name", name))
		return
	}
	mode := svc.AutoRollbackOnSLOBurn
	if mode == "" {
		mode = store.AutoRollbackSLOBurnOff
	}
	writeJSON(w, http.StatusOK, autoRollbackSLOBurnSettingResource{Mode: mode})
}

// handleSetAutoRollbackSLOBurn handles PUT
// /api/v1/apps/{name}/auto-rollback-slo-burn: sets name's mode for
// automatic rollback on an SLO burn-rate alert, the per-app switch
// internal/alerting.MaybeAutoRollbackOnSLOBurn checks before acting on a
// firing KindSLOBurn rule's app. "off" by default
// (migrations/0251_service_auto_rollback_on_slo_burn.sql), matching
// AutoRollbackOnCrashloop's own opt-in-by-default shape.
func (rt *Router) handleSetAutoRollbackSLOBurn(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	var req setAutoRollbackSLOBurnRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if !validSLOBurnAutoRollbackModes[req.Mode] {
		writeError(w, http.StatusBadRequest, "mode must be one of: off, auto, dry_run, pause_for_human")
		return
	}

	if err := rt.apps.SetServiceAutoRollbackOnSLOBurn(r.Context(), name, req.Mode); err != nil {
		if errors.Is(err, store.ErrServiceNotFound) {
			writeError(w, http.StatusNotFound, "app not found")
			return
		}
		rt.internalError(w, "api: set auto-rollback-slo-burn failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, autoRollbackSLOBurnSettingResource(req))
}

const imageRefusedMessage = "this image may not be deployed to this app's environment"

// setDesiredImage points existing's image at image and saves it: the
// same mutation handleTriggerDeploy and handlePromoteApp (promote.go)
// both drive, clearing EnvDirty the same way RestartService already
// does for a real redeploy.
func (rt *Router) setDesiredImage(ctx context.Context, existing store.DesiredService, image string) (store.DesiredService, error) {
	build := func(base store.DesiredService) store.DesiredService {
		next := base
		next.Image = image
		next.ProcessUpdate, next.SkipRelease = existing.ProcessUpdate, existing.SkipRelease
		next.EnvDirty = store.EnvChangedSince(existing, base)
		// Template grants belong to the template's own image; another image must not inherit them.
		if !docker.ImageIdentityMatches(existing.Image, image) {
			next.GrantedCaps = nil
		}
		return next
	}
	updated := build(existing)
	if st, msg := rt.checkServiceImageRepo(ctx, updated); st != 0 {
		return store.DesiredService{}, errors.New(msg)
	}
	updated, err := store.SaveRebased(ctx, updated, rt.getUnmoved(existing.Image), rt.apps.SaveDesiredService, build)
	if err != nil {
		return store.DesiredService{}, err
	}
	return updated, nil
}

// promoteImage makes image live on target after its snapshot policy ran, and records the attempt.
func (rt *Router) promoteImage(ctx context.Context, target store.DesiredService, image string) (store.DesiredService, error) {
	if err := rt.blockNodeDeploy(ctx, target, image, store.DeployAttemptSourcePromote); err != nil {
		return store.DesiredService{}, err
	}
	if err := rt.checkExternalGate(ctx, target.Name, "", image, ""); err != nil {
		return store.DesiredService{}, err
	}
	finish, err := rt.BeforeRelease(ctx, target.Name, "")
	if err != nil {
		return store.DesiredService{}, err
	}
	updated, attemptID, err := rt.restoreImage(ctx, target, image)
	finish(ctx, attemptID)
	return updated, err
}

// restoreImage is promoteImage without the snapshot: undoing a promotion returns to a release that
// already ran, which no broken backup may block.
func (rt *Router) restoreImage(ctx context.Context, target store.DesiredService, image string) (store.DesiredService, string, error) {
	updated, err := rt.setDesiredImage(ctx, target, image)
	if err != nil {
		return store.DesiredService{}, "", err
	}
	return updated, rt.recordResolvedDeployAttempt(ctx, updated, image, store.DeployAttemptSourcePromote, deploy.ImageResolution{}, nil), nil
}

// writeSnapshotError answers a deploy BeforeRelease stopped.
func (rt *Router) writeSnapshotError(w http.ResponseWriter, err error, name string) {
	if msg, ok := snapshotRefusal(err); ok {
		writeError(w, http.StatusConflict, msg)
		return
	}
	rt.internalError(w, "api: pre-deploy snapshot check failed", err, slog.String("name", name))
}

// recordPlainDeployAttempt records a deploy_attempts row for the plain
// image-tag path (create, update, and manual redeploy/rollback all share
// it): it deserves history and rollback treatment just like the two
// build-triggering paths, even with no build step to wait on. svc is the
// service's desired state as of this trigger (already carrying image, in
// every real call site), snapshotted onto the row for
// GET .../deploys/compare. See recordInstantDeployAttempt for the
// mechanics.
func (rt *Router) recordPlainDeployAttempt(ctx context.Context, svc store.DesiredService, image string) string {
	return rt.recordResolvedDeployAttempt(ctx, svc, image, store.DeployAttemptSourceImage, deploy.ImageResolution{}, nil)
}

// recordInstantDeployAttempt saves and immediately finishes (as
// succeeded) a deploy_attempts row for a trigger with no build step and
// no async work to wait on: the caller's own desired-state write has
// already fully completed by the time this runs. source distinguishes
// the plain image-tag path (recordPlainDeployAttempt) from the
// compose/template fan-out path (apps_compose.go's handleDeployCompose),
// which calls this directly with DeployAttemptSourceCompose once per
// service.
//
// A failure here (minting the ID, or either store call) is logged, not
// returned as the caller's own error: the desired-state write already
// succeeded, so a history-tracking hiccup must never turn an otherwise-
// successful deploy trigger into a client-visible failure.
func (rt *Router) recordInstantDeployAttempt(ctx context.Context, svc store.DesiredService, image, source string) {
	rt.recordResolvedDeployAttempt(ctx, svc, image, source, deploy.ImageResolution{}, nil)
}

// recordResolvedDeployAttempt is recordInstantDeployAttempt carrying the
// image resolution: the digest, how it was obtained and, for a local-only
// image, a short reason so history never shows an unexplained blank. pre
// holds trace steps measured before the attempt had an id (nil for none);
// they are written to the new attempt together with its config step.
func (rt *Router) recordResolvedDeployAttempt(ctx context.Context, svc store.DesiredService, image, source string, res deploy.ImageResolution, pre *deploytrace.Tracer) string {
	// A client that disconnects must not leave the row running.
	ctx = context.WithoutCancel(ctx)
	serviceName := svc.Name
	id, err := store.NewDeployAttemptID()
	if err != nil {
		rt.logger.Error("api: record deploy attempt: mint id failed", slog.String("error", err.Error()), slog.String("name", serviceName))
		return ""
	}
	digestReason, reason := describeResolution(res)
	if reason == "" && source == store.DeployAttemptSourceImage {
		reason = imageUpdateReviewLine(svc.Image, res.Digest, image)
	}
	attempt := store.DeployAttempt{
		ID: id, ServiceName: serviceName, Image: image,
		Source: source,
		Status: store.DeployAttemptStatusRunning, StartedAt: time.Now(),
		Snapshot:    store.NewDeployAttemptSnapshot(svc),
		ImageDigest: res.Digest, DigestReason: digestReason, Reason: reason,
	}
	rt.inheritCommit(ctx, &attempt)
	if err := rt.deployAttempts.SaveDeployAttempt(ctx, attempt); err != nil {
		rt.logger.Error("api: record deploy attempt: save failed", slog.String("error", err.Error()), slog.String("attempt_id", id))
		return ""
	}
	rt.traceInstantDeploy(ctx, id, svc, image, source, res, pre)
	status, failMsg := store.DeployAttemptStatusSucceeded, ""
	// Known to fail at create: the reconciler can report it before this row exists.
	if len(svc.SecretFileEnv) > 0 && !svc.Suspended {
		if err := rt.secretFilesHostErr(); err != nil {
			status, failMsg = store.DeployAttemptStatusFailed, fmt.Sprintf("create %q: %v", serviceName, err)
		}
	}
	if err := rt.deployAttempts.FinishDeployAttempt(ctx, id, status, time.Now(), failMsg); err != nil {
		rt.logger.Error("api: record deploy attempt: finish failed", slog.String("error", err.Error()), slog.String("attempt_id", id))
		return id
	}
	if status == store.DeployAttemptStatusSucceeded {
		rt.attestFinishedAttempt(ctx, id)
	}
	return id
}

// imageUpdateReviewLine summarises an automatic image update for review: the digest
// change and where to read what changed. Empty when the digest did not move.
func imageUpdateReviewLine(prevImage, newDigest, ref string) string {
	prev := docker.ImageDigestOf(prevImage)
	if newDigest == "" || prev == newDigest {
		return ""
	}
	if prev == "" {
		prev = "none"
	}
	line := "ImageUpdate: " + shortDigest(prev) + " to " + shortDigest(newDigest)
	if link := imageChangelogLink(ref); link != "" {
		line += "; changes: " + link
	}
	return line
}

// imageChangelogLink points at the registry page that lists the image's tags and
// releases. Only registries with a stable public URL shape get one.
func imageChangelogLink(ref string) string {
	repo := docker.UnpinImageRef(ref)
	if i := strings.LastIndex(repo, ":"); i > strings.LastIndex(repo, "/") {
		repo = repo[:i]
	}
	parts := strings.Split(repo, "/")
	switch {
	case len(parts) == 3 && parts[0] == "ghcr.io":
		return "https://github.com/" + parts[1] + "/" + parts[2] + "/pkgs/container/" + parts[2]
	case len(parts) == 1:
		return "https://hub.docker.com/_/" + parts[0]
	case len(parts) == 2 && !strings.ContainsAny(parts[0], ".:"):
		return "https://hub.docker.com/r/" + parts[0] + "/" + parts[1]
	}
	return ""
}

// crashBackoffResource is the restart delay of a crash-looping app, parsed from its
// Ready condition so no second source of truth exists. Stopping the app ends retries.
type crashBackoffResource struct {
	Restarts       int       `json:"restarts"`
	RetryInSeconds int       `json:"retry_in_seconds"`
	NextRestartAt  time.Time `json:"next_restart_at"`
}

func crashBackoffFrom(conditions []reconcile.Condition, now time.Time) *crashBackoffResource {
	for _, c := range conditions {
		if c.Reason != deploysafety.ReasonCrashLoopBackOff {
			continue
		}
		if n, wait, ok := deploysafety.ParseCrashLoop(c.Message); ok {
			return &crashBackoffResource{Restarts: n, RetryInSeconds: int(wait.Seconds()), NextRestartAt: now.Add(wait).UTC()}
		}
	}
	return nil
}

// describeResolution maps an image resolution to the digest reason and the
// short attempt reason to record. A local-only image (no registry digest)
// is reported as LocalImage instead of a blank.
func describeResolution(res deploy.ImageResolution) (digestReason, reason string) {
	digestReason = res.Reason
	switch {
	case res.LocalID != "" && docker.ImageDigestOf(res.Image) == "" && res.Reason != store.DigestReasonLocalBuild:
		return store.DigestReasonLocalImage, "LocalImage: no registry digest, running the local image"
	case res.Reason == store.DigestReasonUnresolved:
		return digestReason, "Unresolved: image not found in a registry or locally"
	}
	return digestReason, ""
}

// handleDeployHistory lists an app's past deploys, newest first, with their outcome.
//
// handleDeployHistory handles GET /api/v1/apps/{name}/deploys. It
// surfaces the application controller's stored reconcile conditions for
// this app, per the reconciler contract that every reconcile emits a
// status condition with a reason string, stored and shown in the UI.
// This is current reconcile status, not a log of past deploy attempts:
// internal/store.UpsertConditions only ever persists the latest
// condition per (controller, condition type) pair, it has no history
// table. Router.go's package doc comment tracks that as a real gap
// rather than something this handler fakes with an invented log format.
func (rt *Router) handleDeployHistory(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !rt.requireReadableApp(w, r, name) {
		return
	}

	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: deploy history: load app failed", err, slog.String("name", name))
		return
	}

	conditions, err := rt.appStatusConditions(r.Context(), *svc)
	if err != nil {
		rt.internalError(w, "api: deploy history failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, conditions)
}

// appStatusConditions is the one place the app's status conditions are
// assembled, shared by the deploys and status routes.
func (rt *Router) appStatusConditions(ctx context.Context, svc store.DesiredService) ([]reconcile.Condition, error) {
	conditions, err := rt.deploys.GetConditions(ctx, applicationControllerName(svc.Name))
	if err != nil {
		return nil, err
	}
	// This app's own controller never sees CrossNodeIngress, reported
	// under the ingress controller's own singleton name: see
	// crossNodeIngressAppCondition's doc comment.
	if cond := rt.crossNodeIngressAppCondition(ctx, svc); cond != nil {
		conditions = append(conditions, *cond)
	}
	return rt.markRestartRollingOut(ctx, svc, clearStaleSuspended(svc, conditions)), nil
}

// clearStaleSuspended stops reporting Suspended for an app that was started. The
// stored condition lingers until the controller finishes its next pass, which a
// retry backoff can delay for minutes.
func clearStaleSuspended(svc store.DesiredService, conditions []reconcile.Condition) []reconcile.Condition {
	if svc.Suspended {
		return conditions
	}
	out := slices.Clone(conditions)
	for i, c := range out {
		if c.Type == reconcile.ConditionTypeReady && c.Reason == "Suspended" {
			out[i] = reconcile.Condition{Type: c.Type, Status: reconcile.ConditionUnknown, Reason: "Starting", Message: "the app was started; waiting for the controller to confirm it is ready", LastTransitionTime: c.LastTransitionTime}
		}
	}
	return out
}

// handleAppStatus returns an app's live status, health and latest deploy outcome.
//
// handleAppStatus handles GET /api/v1/apps/{name}/status: the same
// conditions as the deploys route plus the newest deploy's outcome, computed
// by applyDeployOutcome so clients never re-derive the crash-loop rule.
func (rt *Router) handleAppStatus(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: app status: load app failed", err, slog.String("name", name))
		return
	}
	conditions, err := rt.appStatusConditions(r.Context(), *svc)
	if err != nil {
		rt.internalError(w, "api: app status failed", err, slog.String("name", name))
		return
	}
	out := appStatusResource{Conditions: conditions, Backoff: crashBackoffFrom(conditions, time.Now())}
	if rt.deployAttempts != nil {
		newest, err := rt.latestDeployAttempt(r.Context(), name)
		if err != nil {
			rt.logger.Warn("api: app status: list attempts failed", slog.String("error", err.Error()), slog.String("name", name))
		} else if newest != nil {
			var res deployAttemptResource
			applyDeployOutcome(&res, *newest, true, conditions)
			out.DeployID = newest.ID
			out.Outcome = res.Outcome
			out.OutcomeReason = res.OutcomeReason
			out.RolloutCrashLoopRestarts = res.RolloutCrashLoopRestarts
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// appStatusResource is the GET /apps/{name}/status body; the outcome fields
// match the deploy responses and are empty when the app has no deploys.
type appStatusResource struct {
	Conditions               []reconcile.Condition `json:"conditions"`
	DeployID                 string                `json:"deploy_id,omitempty"`
	Outcome                  string                `json:"outcome,omitempty"`
	OutcomeReason            string                `json:"outcome_reason,omitempty"`
	RolloutCrashLoopRestarts int                   `json:"rollout_crash_loop_restarts,omitempty"`
	Backoff                  *crashBackoffResource `json:"backoff,omitempty"`
}

// markRestartRollingOut replaces a stored Ready=True while the newest attempt
// is a restart that is not serving yet: that Ready belongs to the old container.
func (rt *Router) markRestartRollingOut(ctx context.Context, svc store.DesiredService, conditions []reconcile.Condition) []reconcile.Condition {
	if rt.deployAttempts == nil || svc.Suspended {
		return conditions
	}
	latest, err := rt.latestDeployAttempt(ctx, svc.Name)
	if err != nil || latest == nil {
		return conditions
	}
	newest := *latest
	if newest.Source != store.DeployAttemptSourceRestart || newest.Status != store.DeployAttemptStatusSucceeded || newest.RolloutState == store.RolloutStateServing {
		return conditions
	}
	out := slices.Clone(conditions)
	for i, c := range out {
		if c.Type == reconcile.ConditionTypeReady && c.Status == reconcile.ConditionTrue {
			out[i] = reconcile.Condition{Type: c.Type, Status: reconcile.ConditionFalse, Reason: "RollingOut", Message: "restart in progress: the new container has not passed readiness yet", LastTransitionTime: newest.StartedAt}
		}
	}
	return out
}

// recreateSignals are the facts that make a same-image redeploy recreate the
// container instead of leaving it alone.
type recreateSignals struct {
	containerStopped bool
	latestFailed     bool
	failingReason    string
	envChanged       bool
	configPending    bool
}

var recreateFailureReasons = map[string]bool{
	deploysafety.ReasonReadinessFailed:       true,
	deploysafety.ReasonExitedDuringReadiness: true,
	deploysafety.ReasonWatchCrashloop:        true,
	"CrashLoopBackOff":                       true,
	"ContainerCrashed":                       true,
}

func (s recreateSignals) needed() bool {
	return s.containerStopped || s.latestFailed || recreateFailureReasons[s.failingReason] || s.envChanged || s.configPending
}

// redeployNeedsRecreate gathers the signals from existing status helpers.
// Pending changes are the ones the app page shows, so a redeploy applies them.
func (rt *Router) redeployNeedsRecreate(ctx context.Context, existing store.DesiredService) bool {
	sig := recreateSignals{envChanged: existing.EnvDirty}
	if st, ok := rt.appRunState(ctx, existing.Name); ok && !st.Running {
		sig.containerStopped = true
	}
	if rt.deploys != nil {
		sig.failingReason, _ = rt.failingReadyCondition(ctx, existing.Name)
	}
	if rt.deployAttempts != nil {
		if last, ok, err := rt.latestAttempt(ctx, existing.Name); err == nil && ok {
			sig.latestFailed = last.Status == store.DeployAttemptStatusFailed
		}
	}
	if sig.needed() {
		return true
	}
	// A restored config arrives with the latch cleared, but the stored row still owes a restart.
	stored, err := rt.apps.GetDesiredService(ctx, existing.Name)
	if err == nil && stored != nil {
		sig.envChanged = stored.EnvDirty
	}
	pending, err := rt.computePendingChanges(ctx, existing)
	if err != nil {
		rt.logger.Warn("api: redeploy: pending changes unknown", slog.String("name", existing.Name), slog.String("error", err.Error()))
	}
	// Drift stays visible until the new container is live; recreating again would only restart that rollout.
	sig.configPending = pending.Pending && (stored == nil || !rt.recreateInFlight(ctx, existing, *stored))
	return sig.needed()
}
