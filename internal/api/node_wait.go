package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/diskguard"
	"github.com/glincker/levelrail/internal/release"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	overrideWhileWaitingMessage = "an override only works for a deploy that runs now: the app's server is offline, and every check runs again when it is back"
	waitAppGoneReason           = "Canceled: the app no longer exists"
	buildRoutePattern           = "POST /api/v1/apps/{name}/builds"
	waitNeedsApprovalMessage    = "deploys to this app need approval now, and a build cannot be approved: deploy the image, or push the commit"
)

// nodeWaitResource says which offline server a deploy waits for and until when.
type nodeWaitResource struct {
	Node      string    `json:"node"`
	ExpiresAt time.Time `json:"expires_at"`
}

// nodeWaitOf is the wait of a held attempt, nil when it waits for something else.
func nodeWaitOf(a store.DeployAttempt) *nodeWaitResource {
	// ref: c9b2971bcb8a
	if a.Status != store.DeployAttemptStatusHeld {
		return nil
	}
	hr, ok := queuedRequest(a)
	if !ok || hr.NodeWait == nil {
		return nil
	}
	return &nodeWaitResource{Node: hr.NodeWait.NodeName, ExpiresAt: hr.NodeWait.ExpiresAt}
}

func nodeWaitReason(w deploy.NodeWait) string {
	return "waiting for server " + w.NodeName + " to come back, until " + w.ExpiresAt.UTC().Format(time.RFC3339)
}

// offlineServerOf returns the offline server name runs on, or nil when it is reachable. A compose app
// counts as offline when one of its members is. An unreadable server is an error, never "reachable".
func (rt *Router) offlineServerOf(ctx context.Context, name string) (*store.Node, error) {
	members := []store.DesiredService{}
	svc, err := rt.apps.GetDesiredService(ctx, name)
	switch {
	case err == nil:
		members = append(members, *svc)
	case errors.Is(err, store.ErrServiceNotFound):
		if members, err = rt.composeMembers(ctx, name); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("load app: %w", err)
	}
	for _, m := range members {
		if m.NodeID == "" || rt.nodes == nil {
			continue
		}
		n, err := rt.nodes.GetNode(ctx, m.NodeID)
		if err != nil {
			return nil, fmt.Errorf("load server: %w", err)
		}
		if n.Status == store.NodeStatusOffline {
			return n, nil
		}
	}
	return nil, nil
}

func (rt *Router) newNodeWait(ctx context.Context, n *store.Node) deploy.NodeWait {
	return deploy.NodeWait{NodeID: n.ID, NodeName: n.Name, ExpiresAt: time.Now().UTC().Add(rt.runtimeSettings.DeployOfflineWait(ctx))}
}

// saveNodeWait stores a deploy that waits for n. The newest waiting deploy of an app replaces older ones.
// warning is set when the deploy waits but its message was not kept.
func (rt *Router) saveNodeWait(ctx context.Context, name, image string, hr deploy.HeldRequest, n *store.Node, note string) (id string, wait deploy.NodeWait, warning string, err error) {
	wait = rt.newNodeWait(ctx, n)
	if hr, err = rt.sealHeldBuildArgs(name, hr); err != nil {
		return "", wait, "", err
	}
	if id, err = deploy.HoldForNode(ctx, rt.deploySafety, name, image, hr.Origin, hr, wait, note); err != nil {
		return "", wait, "", err
	}
	return id, wait, rt.recordDeployMessage(ctx, name, id), nil
}

// holdIfNodeOffline parks an automatic git deploy while the app's server is offline. A server that cannot be
// read, or a wait that cannot be saved, refuses the deploy so its caller retries instead of deploying now.
func (rt *Router) holdIfNodeOffline(ctx context.Context, name string, hr deploy.HeldRequest, image, origin string) (bool, string) {
	n, err := rt.offlineServerOf(ctx, name)
	if err != nil && !errors.Is(err, store.ErrServiceNotFound) && !errors.Is(err, store.ErrNodeNotFound) {
		rt.logger.Error("api: check offline server failed", slog.String("name", name), slog.String("error", err.Error()))
		return true, serverCheckFailedPrefix + " the deploy was not started\n"
	}
	if n == nil {
		return false, ""
	}
	hr.Origin = origin
	if actor, ok := gitDeployActorFrom(ctx); ok {
		hr.RequestedByType, hr.RequestedBy, hr.RequestedByName = actor.Type, actor.ID, actor.Name
	}
	id, wait, warning, err := rt.saveNodeWait(ctx, name, image, hr, n, "")
	if err != nil {
		rt.logger.Error("api: hold deploy for offline server failed", slog.String("name", name), slog.String("error", err.Error()))
		return true, serverCheckFailedPrefix + " the deploy could not be held until it is back\n"
	}
	msg := fmt.Sprintf("held: server %s is offline, deploy %s will run when it is back (until %s)", n.Name, id, wait.ExpiresAt.Format(time.RFC3339))
	return true, joinWarnings(msg, warning) + "\n"
}

// holdDeployForNode answers an image deploy whose server is offline: nothing changes until it is back.
func (rt *Router) holdDeployForNode(w http.ResponseWriter, r *http.Request, svc store.DesiredService, req deployTriggerRequest, n *store.Node, lintNote string) {
	ctx := r.Context()
	actorType, actorID, actorName, ok := rt.currentActor(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	if status, msg := rt.enforceImageSignatureFor(ctx, svc.Name, req.Image); status != 0 {
		writeError(w, status, msg)
		return
	}
	id, wait, warning, err := rt.saveNodeWait(ctx, svc.Name, req.Image, deploy.HeldRequest{
		Kind: deploy.HeldKindImage, Image: req.Image, Pull: req.Pull, ReleaseID: req.releaseID, HookHash: req.hookHash,
		Origin: store.DeployAttemptSourceImage, RequestedByType: actorType, RequestedBy: actorID, RequestedByName: actorName,
	}, n, lintNote)
	if err != nil {
		rt.internalError(w, "api: hold deploy for offline server failed", err, slog.String("name", svc.Name))
		return
	}
	res := toAppResource(svc)
	rt.attachSecretPolicy(ctx, &res, svc)
	writeJSON(w, http.StatusAccepted, deployTriggerResult{
		appResource: &res, DeployID: id, Warning: joinWarnings(req.imageWarning, warning),
		WaitingForNode: &nodeWaitResource{Node: wait.NodeName, ExpiresAt: wait.ExpiresAt},
	})
}

// holdBuildForNode parks a manual build whose server is offline. handled false means build now; a nil
// response with handled true means an error was written.
func (rt *Router) holdBuildForNode(w http.ResponseWriter, r *http.Request, svc store.DesiredService, req triggerBuildRequest, buildReq deploy.Request, freezeNote string, allowPrivate bool) (resp *triggerBuildResponse, handled bool) {
	ctx := r.Context()
	if rt.deploySafety == nil || strings.HasPrefix(req.RepoURL, inlineURLPrefix) {
		return nil, false
	}
	n, err := rt.offlineNodeFor(ctx, svc)
	if err != nil {
		rt.writeNodeUnreadable(w, svc.Name, err)
		return nil, true
	}
	if n == nil {
		return nil, false
	}
	if freezeNote != "" {
		writeError(w, http.StatusBadRequest, overrideWhileWaitingMessage)
		return nil, true
	}
	actorType, actorID, actorName, ok := rt.currentActor(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return nil, true
	}
	body, err := json.Marshal(req)
	if err != nil {
		rt.internalError(w, "api: hold build: marshal request failed", err, slog.String("name", svc.Name))
		return nil, true
	}
	hr := deploy.HeldRequest{
		Kind: deploy.HeldKindBuild, Build: body, AllowPrivateRepoAuth: allowPrivate, CommitLabel: req.Ref,
		Origin: store.DeployAttemptSourceManual, RequestedByType: actorType, RequestedBy: actorID, RequestedByName: actorName,
	}
	if req.Build.Type != spec.BuildImage {
		hr.Branch = req.Ref
	}
	id, wait, warning, err := rt.saveNodeWait(ctx, svc.Name, buildReq.ImageRepo+":"+buildReq.CommitSHA, hr, n, "")
	if err != nil {
		rt.internalError(w, "api: hold build for offline server failed", err, slog.String("name", svc.Name))
		return nil, true
	}
	return &triggerBuildResponse{
		ID: id, Status: store.DeployAttemptStatusHeld, WaitReason: nodeWaitReason(wait), Warning: warning,
		WaitingForNode: &nodeWaitResource{Node: wait.NodeName, ExpiresAt: wait.ExpiresAt},
	}, true
}

// HeldDeployGate decides on every pass whether a held deploy may run. A deploy that waits for a server
// ends when a newer deploy ran or its time is up; anything that cannot be read keeps it waiting.
func (rt *Router) HeldDeployGate(ctx context.Context, a store.DeployAttempt, frozen bool) (deploy.GateVerdict, string) {
	hr, ok := queuedRequest(a)
	waits := hr.NodeWait != nil
	// An unreadable request or a build a restart cut off never runs again: its handler only ends it.
	if !ok || (hr.Kind == deploy.HeldKindBuild && (!waits || strings.HasSuffix(a.Reason, store.DeployReasonReleaseInterrupted))) {
		return deploy.GateOpen, ""
	}
	if rt.shutdown.isDraining() {
		return deploy.GateWait, ""
	}
	n, err := rt.offlineServerOf(ctx, a.ServiceName)
	if waits {
		if errors.Is(err, store.ErrServiceNotFound) {
			return deploy.GateSuperseded, waitAppGoneReason
		}
		newer, nerr := rt.hasNewerDeploy(ctx, a)
		if nerr == nil && newer {
			return deploy.GateSuperseded, store.DeployReasonSuperseded
		}
		err = errors.Join(err, nerr)
		if time.Now().After(hr.NodeWait.ExpiresAt) {
			return deploy.GateExpired, "Expired: server " + hr.NodeWait.NodeName + " did not come back in time, so this deploy was not run. Deploy again when it is online."
		}
	} else if errors.Is(err, store.ErrServiceNotFound) || errors.Is(err, store.ErrNodeNotFound) {
		// Nothing to wait for: the handler reports a missing app itself.
		err = nil
	}
	running, aerr := rt.appHasRunningAttempt(ctx, a.ServiceName)
	if err != nil || aerr != nil {
		rt.logger.Warn("api: held deploy keeps waiting, its app could not be checked", slog.String("attempt_id", a.ID),
			slog.String("name", a.ServiceName), slog.Any("error", errors.Join(err, aerr)))
		return deploy.GateWait, ""
	}
	if frozen || running || rt.composeMemberFreeze(ctx, a.ServiceName, deploy.FreezeStatus{}).Frozen || rt.heldAppProtected(ctx, a.ServiceName) {
		return deploy.GateWait, ""
	}
	if n != nil {
		// A freeze that ended while the server is offline starts the wait now.
		if !waits && (hr.Kind == deploy.HeldKindImage || hr.Kind == deploy.HeldKindGit) {
			rt.parkHeldForNode(ctx, a, hr, n)
		}
		return deploy.GateWait, ""
	}
	if hr.Kind == deploy.HeldKindBuild {
		rt.queueWaitingBuild(ctx, a)
		return deploy.GateWait, ""
	}
	return deploy.GateOpen, ""
}

// appHasRunningAttempt reads only the queued and running attempts when the store can.
func (rt *Router) appHasRunningAttempt(ctx context.Context, name string) (bool, error) {
	var attempts []store.DeployAttempt
	var err error
	if p, ok := rt.deployAttempts.(deployAttemptPager); ok {
		attempts, err = p.ListWaitingDeployAttempts(ctx, name)
	} else {
		attempts, err = rt.deployAttempts.ListDeployAttempts(ctx, name)
	}
	return slices.ContainsFunc(attempts, func(o store.DeployAttempt) bool { return o.Status == store.DeployAttemptStatusRunning }), err
}

// hasNewerDeploy walks back only as far as a's own start. The margin of one second covers stored
// timestamps that do not sort by time within the same second.
func (rt *Router) hasNewerDeploy(ctx context.Context, a store.DeployAttempt) (bool, error) {
	newer := false
	floor := a.StartedAt.Truncate(time.Second)
	err := rt.walkDeployAttempts(ctx, a.ServiceName, func(o store.DeployAttempt) bool {
		newer = newerDeployThan(a, []store.DeployAttempt{o})
		return newer || o.StartedAt.Before(floor)
	})
	return newer, err
}

// heldAppProtected reports whether the app, or a member of a compose app, is protected or cannot be checked.
func (rt *Router) heldAppProtected(ctx context.Context, name string) bool {
	if rt.appProtectedReason(ctx, name) != "" {
		return true
	}
	members, err := rt.composeMembers(ctx, name)
	if err != nil {
		return !errors.Is(err, store.ErrServiceNotFound)
	}
	return slices.ContainsFunc(members, func(m store.DesiredService) bool { return rt.appProtectedReason(ctx, m.Name) != "" })
}

// queueWaitingBuild hands a build whose server is back to the deploy queue, which applies the build slots and caps.
func (rt *Router) queueWaitingBuild(ctx context.Context, a store.DeployAttempt) {
	rt.buildStartMu.Lock()
	_, err := rt.deploySafety.MoveWaitingDeploy(ctx, a.ID, store.DeployAttemptStatusHeld, store.DeployAttemptStatusQueued, "", a.StartedAt, time.Now())
	rt.buildStartMu.Unlock()
	if err != nil {
		rt.logger.Warn("api: queue waiting build failed", slog.String("attempt_id", a.ID), slog.String("error", err.Error()))
		return
	}
	rt.kickDeployQueue(ctx)
}

// settleWaitingBuild records a started build that did not run: back to waiting when something could not be
// checked yet, superseded when a newer deploy took its place. It reports whether the attempt is settled.
func (rt *Router) settleWaitingBuild(ctx context.Context, a store.DeployAttempt, cause error) bool {
	if !errors.Is(cause, deploy.ErrDeferred) && !errors.Is(cause, deploy.ErrReleaseSuperseded) {
		return false
	}
	// A cancel that came in during the checks wins, or the deploy would wait and run after all.
	if rt.finishCanceled(ctx, a.ID, cause) {
		return true
	}
	var err error
	if errors.Is(cause, deploy.ErrDeferred) {
		_, err = rt.deploySafety.MoveWaitingDeploy(ctx, a.ID, store.DeployAttemptStatusRunning, store.DeployAttemptStatusHeld, "Released: "+cause.Error(), a.StartedAt, time.Now())
	} else {
		_, err = rt.deploySafety.TransitionDeployAttempt(ctx, a.ID, store.DeployAttemptStatusRunning, store.DeployAttemptStatusSuperseded, store.DeployReasonSuperseded)
	}
	if err != nil {
		rt.logger.Error("api: settle waiting build failed", slog.String("attempt_id", a.ID), slog.String("error", err.Error()))
	}
	return err == nil
}

func (rt *Router) parkHeldForNode(ctx context.Context, a store.DeployAttempt, hr deploy.HeldRequest, n *store.Node) {
	wait := rt.newNodeWait(ctx, n)
	hr.NodeWait = &wait
	payload, err := json.Marshal(hr)
	if err == nil {
		_, err = rt.deploySafety.ParkHeldDeployForNode(ctx, a.ID, string(payload), deploy.NodeWaitReason(wait))
	}
	if err != nil {
		rt.logger.Warn("api: park held deploy for offline server failed", slog.String("attempt_id", a.ID), slog.String("error", err.Error()))
	}
}

// newerDeployThan reports whether another deploy of the app started after a. Failed and canceled ones
// changed nothing, and a restart, start or stop keeps the image, so they do not count.
func newerDeployThan(a store.DeployAttempt, attempts []store.DeployAttempt) bool {
	for _, o := range attempts {
		if o.ID == a.ID || !o.StartedAt.After(a.StartedAt) {
			continue
		}
		switch o.Source {
		case store.DeployAttemptSourceRestart, store.DeployAttemptSourceStart, store.DeployAttemptSourceStop:
			continue
		}
		switch o.Status {
		case store.DeployAttemptStatusSucceeded, store.DeployAttemptStatusRunning, store.DeployAttemptStatusQueued,
			store.DeployAttemptStatusPending, store.DeployAttemptStatusAwaitingApproval:
			return true
		}
	}
	return false
}

// HeldDeployExpired tells the app's deploy channels that a deploy waited too long and never ran.
func (rt *Router) HeldDeployExpired(ctx context.Context, a store.DeployAttempt, reason string) {
	if rt.deployNotifier == nil {
		return
	}
	rt.deployNotifier.Dispatch(ctx, resourceIDForApp(a.ServiceName), alerting.DeployOutcome{
		AppName: a.ServiceName, Image: a.Image, Succeeded: false, Error: reason,
	})
}

// waitedDeployApp loads the app of a deploy whose server is back and repeats the checks that may have
// changed while it waited: the server, the app's protection, the requester's access and room on the server.
func (rt *Router) waitedDeployApp(ctx context.Context, a store.DeployAttempt, req deploy.HeldRequest, op diskguard.Op) (*store.DesiredService, error) {
	svc, err := rt.apps.GetDesiredService(ctx, a.ServiceName)
	if errors.Is(err, store.ErrServiceNotFound) {
		return nil, errors.New("the app no longer exists")
	}
	if err != nil {
		return nil, fmt.Errorf("%w: the app could not be loaded", deploy.ErrDeferred)
	}
	if n, nerr := rt.offlineNodeFor(ctx, *svc); nerr != nil || n != nil {
		return nil, fmt.Errorf("%w: the server is offline or could not be checked", deploy.ErrDeferred)
	}
	if rt.heldAppProtected(ctx, a.ServiceName) {
		return nil, fmt.Errorf("%w: the app is protected or could not be checked", deploy.ErrDeferred)
	}
	if req.RequestedByType == "" || req.RequestedBy == "" {
		return nil, errors.New("who started this deploy is not recorded; deploy again")
	}
	allowed, err := rt.requesterMayStillDeploy(ctx, a.ServiceName, req.RequestedByType, req.RequestedBy, true, false)
	if err != nil {
		return nil, fmt.Errorf("%w: requester access could not be checked", deploy.ErrDeferred)
	}
	if !allowed {
		return nil, errors.New(requesterLostDeployReason)
	}
	if svc.BuildOnly() {
		return nil, errors.New(buildOnlyDeployMessage)
	}
	if err := rt.diskGuard.Refuse(op); err != nil {
		return nil, fmt.Errorf("%w: %w", deploy.ErrDeferred, err)
	}
	if why := rt.nodeBlockReason(ctx, svc.NodeID); why != "" {
		return nil, fmt.Errorf("%w: the server is out of room (%s)", deploy.ErrDeferred, why)
	}
	return svc, nil
}

// chargeWaitedDeploy counts a waited deploy against its agent's cap of the day it runs.
func (rt *Router) chargeWaitedDeploy(ctx context.Context, a store.DeployAttempt, req deploy.HeldRequest) error {
	if req.NodeWait == nil {
		return nil
	}
	msg, err := rt.chargeScheduledPromotion(ctx, store.ScheduledDeploy{
		CreatedByType: req.RequestedByType, CreatedBy: req.RequestedBy, CreatedAt: a.StartedAt,
	}, time.Now())
	if err != nil {
		return fmt.Errorf("%w: the agent's deploy cap could not be checked", deploy.ErrDeferred)
	}
	if msg != "" {
		return errors.New(msg)
	}
	return nil
}

// releaseWaitingImage runs an image deploy whose server is back, as its requester. Every gate of a
// manual deploy is asked again, and a protected environment gets its approval request now.
func (rt *Router) releaseWaitingImage(ctx context.Context, a store.DeployAttempt, req deploy.HeldRequest) error {
	svc, err := rt.waitedDeployApp(ctx, a, req, diskguard.OpPull)
	if err != nil {
		return err
	}
	if req.RequestedByType == actorTypeRegistryPush {
		if err := rt.waitedPushRefusal(ctx, *svc, req); err != nil {
			return err
		}
	}
	lintNote, lintRefusal, err := rt.migrationLintVerdict(ctx, *svc)
	if err != nil {
		return fmt.Errorf("%w: the migration safety check mode could not be read", deploy.ErrDeferred)
	}
	if lintRefusal != "" {
		return errors.New(lintRefusal)
	}
	candidate := *svc
	candidate.Image = req.Image
	msg, err := rt.deployPolicyRefusal(ctx, candidate)
	if err != nil {
		return fmt.Errorf("%w: the deploy policy could not be checked", deploy.ErrDeferred)
	}
	if msg != "" {
		return errors.New(msg)
	}
	if status, msg := rt.enforceImageSignatureFor(ctx, a.ServiceName, req.Image); status != 0 {
		return errors.New(msg)
	}
	refusal, contractDone := rt.envContractDeployRefusal(ctx, svc, appEventActorSystem)
	if refusal != "" {
		return errors.New(refusal)
	}
	env, protected, err := rt.protectedEnvironmentOf(ctx, a.ServiceName)
	if err != nil {
		return fmt.Errorf("%w: the approval rules could not be checked", deploy.ErrDeferred)
	}
	if err := rt.chargeWaitedDeploy(ctx, a, req); err != nil {
		return err
	}
	if protected {
		// From here a cancel comes too late: the approval is what can still be rejected.
		if err := rt.cancels.Commit(a.ID); err != nil {
			return err
		}
		approval, err := rt.fileDeployApproval(ctx, req.RequestedByType, req.RequestedBy, req.RequestedByName, env, a.ServiceName, "",
			store.DeployApprovalActionDeploy, req.Image, deployApprovalOptions{pull: req.Pull, releaseID: req.ReleaseID})
		if err != nil {
			return fmt.Errorf("request approval: %w", err)
		}
		return &deploy.ParkedError{ApprovalID: approval.ID}
	}
	undo, err := rt.retargetBinding(ctx, *svc, req.ReleaseID, release.ReasonDeploy, req.RequestedByName, "")
	if err != nil {
		return fmt.Errorf("retarget release: %w", err)
	}
	if _, err := rt.executeConfirmedDeploy(ctx, *svc, req.Image, confirmedDeployOptions{
		pull: req.Pull, reason: strings.TrimSpace("Waited for server " + req.NodeWait.NodeName + " " + lintNote),
		beforeSave: func(context.Context) error { return rt.cancels.Commit(a.ID) },
	}); err != nil {
		undo()
		if errors.Is(err, store.ErrDesiredImageRefused) {
			return errors.New(imageRefusedMessage)
		}
		return err
	}
	contractDone()
	return nil
}

// releaseWaitingBuild runs a queued build whose server is back, inside the attempt that waited. The queue
// already applied the freeze, the build slots and the caps.
func (rt *Router) releaseWaitingBuild(ctx context.Context, a store.DeployAttempt, req deploy.HeldRequest) error {
	newer, err := rt.hasNewerDeploy(ctx, a)
	if err != nil {
		return fmt.Errorf("%w: newer deploys could not be checked", deploy.ErrDeferred)
	}
	if newer {
		return deploy.ErrReleaseSuperseded
	}
	svc, err := rt.waitedDeployApp(ctx, a, req, diskguard.OpBuild)
	if err != nil {
		return err
	}
	if req, err = rt.waitedBuildAccess(ctx, a.ServiceName, req); err != nil {
		return err
	}
	_, protected, err := rt.protectedEnvironmentOf(ctx, a.ServiceName)
	if err != nil {
		return fmt.Errorf("%w: the approval rules could not be checked", deploy.ErrDeferred)
	}
	if protected {
		return errors.New(waitNeedsApprovalMessage)
	}
	refusal, contractDone := rt.envContractDeployRefusal(ctx, svc, appEventActorSystem)
	if refusal != "" {
		return errors.New(refusal)
	}
	if err := rt.chargeWaitedDeploy(ctx, a, req); err != nil {
		return err
	}
	// The build finishes the adopted attempt itself, so a failed build stays failed.
	if err := rt.replayManualBuild(ctx, a.ServiceName, req); err != nil {
		return err
	}
	contractDone()
	return nil
}

// waitedBuildAccess repeats the repository checks of a build trigger with what the requester may do now. It can
// take away private repository access the trigger had, never add it.
func (rt *Router) waitedBuildAccess(ctx context.Context, name string, req deploy.HeldRequest) (deploy.HeldRequest, error) {
	req, err := rt.openHeldBuildArgs(name, req)
	if err != nil {
		return req, err
	}
	var body triggerBuildRequest
	if err := json.Unmarshal(req.Build, &body); err != nil {
		return req, fmt.Errorf("decode waiting build request: %w", err)
	}
	if body.Build.Type == spec.BuildImage {
		return req, nil
	}
	abilities, rec, ok, err := rt.principalAbilities(withAgentRoute(ctx, deployRoutePattern), store.AppAutoPromote{
		AppName: name, TargetApp: name, EnabledByType: req.RequestedByType, EnabledByID: req.RequestedBy,
	}, true)
	if err != nil {
		return req, fmt.Errorf("%w: requester access could not be checked", deploy.ErrDeferred)
	}
	if !ok {
		return req, errors.New(requesterLostDeployReason)
	}
	sensitive := hasAbility(abilities, AbilityReadSensitive)
	if sensitive && rec != nil {
		reason, err := rt.agentProductionRefusal(ctx, rec, agentRequest{
			Ability: AbilityReadSensitive, Method: http.MethodPost, Path: strings.Replace(routePath(buildRoutePattern), "{name}", name, 1),
			Pattern: buildRoutePattern, ResourceKind: "app", ResourceName: name,
		})
		if err != nil {
			return req, fmt.Errorf("%w: agent access could not be checked", deploy.ErrDeferred)
		}
		sensitive = reason == ""
	}
	scope, err := rt.principalTeamScope(ctx, req.RequestedByType, req.RequestedBy)
	if err != nil {
		return req, fmt.Errorf("%w: requester teams could not be checked", deploy.ErrDeferred)
	}
	scoped := context.WithValue(ctx, teamScopeKey{}, scope)
	allowed, err := rt.triggerRepoAllowed(scoped, name, body.RepoURL)
	if err != nil {
		return req, fmt.Errorf("%w: the git source could not be checked", deploy.ErrDeferred)
	}
	if !allowed {
		return req, errors.New("repo_url must match the app's connected git source")
	}
	if body.FromCache && !sensitive {
		return req, errors.New("from_cache needs read access to sensitive data, which the requester no longer has")
	}
	req.AllowPrivateRepoAuth = req.AllowPrivateRepoAuth && sensitive && gitHubAppTokenAllowed(scoped)
	return req, nil
}
