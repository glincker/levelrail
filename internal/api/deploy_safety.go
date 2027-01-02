package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// DeploySafetyStore is the store surface for deploy ordering, freeze
// windows and digest history. *store.DB satisfies this structurally.
type DeploySafetyStore interface {
	deploy.OrderedStore
	deploy.Sequencer
	deploy.FreezeStore
	deploy.HeldStore
	ReplaceDeployFreezeWindows(ctx context.Context, scope string, windows []store.DeployFreezeWindow) ([]store.DeployFreezeWindow, error)
	SetDeployAttemptReason(ctx context.Context, id, reason string) error
	ParkHeldDeployForNode(ctx context.Context, id, heldRequest, reason string) (bool, error)
	MoveWaitingDeploy(ctx context.Context, id, from, to, reason string, startedAt, now time.Time) (bool, error)
	DeployQueueStore
}

// WithDeploySafety enables freeze windows, the stale-deploy guard and
// digest resolution for image deploys. resolver may be nil.
func WithDeploySafety(s DeploySafetyStore, resolver docker.ImageResolver) Option {
	return func(rt *Router) {
		rt.deploySafety = s
		rt.imageResolver = resolver
	}
}

// appImageDigest is the content identity toAppResource reports.
func appImageDigest(svc store.DesiredService) string {
	if d := docker.ImageDigestOf(svc.Image); d != "" {
		return d
	}
	return svc.LocalImageID()
}

// freezeOverride is the manual-deploy escape hatch from a freeze window.
type freezeOverride struct {
	Override bool   `json:"override_freeze,omitempty"`
	Reason   string `json:"override_reason,omitempty"`
	// rollback lets an operator rollback pass the emergency lock; set by the server, never read from the body.
	rollback bool
}

// freezeGate answers a manual deploy during a freeze: 423 without an
// override, otherwise the note recorded on the attempt. ok false means a
// response was already written.
func (rt *Router) freezeGate(w http.ResponseWriter, r *http.Request, name string, o freezeOverride) (note string, ok bool) {
	// Protection has no override: a protected app takes no deploy path at all.
	if rt.refuseIfProtected(w, r, name) {
		return "", false
	}
	if rt.deploySafety == nil {
		return "", true
	}
	status, err := deploy.CheckFreeze(r.Context(), rt.deploySafety, name, time.Now())
	if err != nil {
		rt.internalError(w, "api: check deploy freeze failed", err, slog.String("name", name))
		return "", false
	}
	if !status.Frozen {
		return "", true
	}
	if status.Locked && o.rollback {
		return "", true
	}
	if status.Locked {
		writeCodedError(w, http.StatusLocked, errCodeEmergencyLocked, (&deploy.FrozenError{Status: status}).Error()+"; a root user lifts it with the emergency unlock")
		return "", false
	}
	if !o.Override {
		code, hint := http.StatusLocked, ""
		if status.Named {
			code, hint = http.StatusConflict, " (needs the root ability)"
		}
		writeError(w, code, (&deploy.FrozenError{Status: status}).Error()+"; to deploy anyway pass override_freeze and override_reason"+hint+" (CLI: --override-freeze --override-reason)")
		return "", false
	}
	if status.Named && !rt.callerHasAbility(r, AbilityRoot) {
		writeError(w, http.StatusForbidden, "overriding a named deploy freeze needs the root ability")
		return "", false
	}
	reason := strings.TrimSpace(o.Reason)
	if reason == "" {
		writeError(w, http.StatusBadRequest, "override_reason is required to deploy during a freeze")
		return "", false
	}
	note = "FreezeOverride: " + reason
	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventFreezeOverride, Title: "Deploy freeze overridden", Detail: reason})
	rt.auditFreezeOverride(r, name, status, reason)
	rt.logger.Warn("api: deploy freeze overridden", slog.String("name", name), slog.String("reason", reason), slog.String("window_id", status.WindowID), slog.String("remote_addr", clientIP(r)))
	return note, true
}

// AuditActionDeployFreezeOverride is the dedicated audit row for a deploy let through a freeze.
const AuditActionDeployFreezeOverride = "deploy_freeze.override"

// auditFreezeOverride records who pushed a deploy through which freeze, so it is findable by action.
func (rt *Router) auditFreezeOverride(r *http.Request, app string, status deploy.FreezeStatus, reason string) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: freeze override audit id failed", slog.String("error", err.Error()))
		return
	}
	a := rt.accessActor(r)
	detail, _ := json.Marshal(map[string]string{"app": app, "freeze_id": status.WindowID, "window": status.WindowName, "reason": reason})
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityDeploy, Method: r.Method, Path: r.URL.Path, StatusCode: http.StatusAccepted,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action:     AuditActionDeployFreezeOverride, Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: freeze override audit save failed", slog.String("error", err.Error()), slog.String("app", app))
	}
}

// freezeStatus reports whether name is inside a deploy freeze window right
// now. A failed lookup reads as not frozen: the POST gate still enforces it.
func (rt *Router) freezeStatus(ctx context.Context, name string) (bool, string) {
	frozen, reason, err := rt.freezeCheck(ctx, name)
	if err != nil {
		return false, ""
	}
	return frozen, reason
}

// freezeCheck is freezeStatus for unattended callers, which must treat an unreadable freeze as blocking.
func (rt *Router) freezeCheck(ctx context.Context, name string) (bool, string, error) {
	return rt.freezeCheckAt(ctx, name, time.Now())
}

// freezeCheckAt answers for a planned time; an emergency lock counts whatever the time is.
func (rt *Router) freezeCheckAt(ctx context.Context, name string, at time.Time) (bool, string, error) {
	if rt.emergencyLockedNow(ctx) {
		return true, "emergency lock", nil
	}
	if rt.deploySafety == nil {
		return false, "", nil
	}
	st, err := deploy.CheckFreeze(ctx, rt.deploySafety, name, at)
	if err != nil {
		return false, "", fmt.Errorf("check deploy freeze: %w", err)
	}
	return st.Frozen, st.Reason, nil
}

// imageTrigger builds the manual image deploy path: digest resolution plus
// ordering, exempt from the stale guard.
func (rt *Router) imageTrigger(_ context.Context, existing store.DesiredService, pull bool, reason string) deploy.ImageTrigger {
	t := deploy.ImageTrigger{
		Store: deployTriggerImageStore{rt}, Nudger: rt.reconcileNudger, Resolver: rt.imageResolver,
		Logger: rt.logger, Source: store.DeployAttemptSourceImage, RequireFresh: pull, Reason: reason,
	}
	t.Signature, t.Snapshot, t.Policy = routerImageSignatureHook{rt}, rt, rt
	if rt.deploySafety != nil {
		t.Ordered, t.Sequencer = rt.deploySafety, rt.deploySafety
	}
	if existing.RegistryCredentialID != "" && rt.imageResolver != nil {
		t.AuthSource, t.CredentialID = routerRegistryAuth{rt}, existing.RegistryCredentialID
	}
	return t
}

// routerRegistryAuth lets an ImageTrigger ask for the login of the image it is resolving.
type routerRegistryAuth struct{ rt *Router }

func (a routerRegistryAuth) RegistryAuth(ctx context.Context, credentialID, image string) (*docker.RegistryAuth, error) {
	return a.rt.registryAuthFor(ctx, credentialID, image)
}

func (rt *Router) registryAuthFor(ctx context.Context, credentialID, image string) (*docker.RegistryAuth, error) {
	if rt.registryToken != nil && rt.registryTokenActive != nil && rt.registryTokenActive() {
		// Token mode rejects the stored htpasswd login, so the built-in host gets a pull-only bearer.
		tok, ok, err := rt.registryToken.MintPullForImage(image)
		if err != nil {
			return nil, fmt.Errorf("mint registry pull token: %w", err)
		}
		if ok {
			return &docker.RegistryAuth{Bearer: tok}, nil
		}
	}
	if rt.registryCredentialSecrets == nil {
		return nil, errors.New("registry credential secrets are not configured")
	}
	cred, err := rt.registryCredentials.GetRegistryCredential(ctx, credentialID)
	if err != nil {
		return nil, fmt.Errorf("get registry credential: %w", err)
	}
	if !docker.CredentialFitsImage(cred.RegistryHost, image) {
		// Never sent to another registry: that request goes out anonymous.
		return nil, nil
	}
	password, err := rt.registryCredentialSecrets.Resolve(ctx, store.RegistryCredentialSecretsKey(credentialID), "password")
	if err != nil {
		return nil, fmt.Errorf("resolve registry credential password: %w", err)
	}
	return &docker.RegistryAuth{Username: cred.Username, Password: password}, nil
}

// nextOrder allocates an automatic deploy's place in its service's order.
func (rt *Router) nextOrder(ctx context.Context, name, commit, before string, at time.Time) *store.DeployOrder {
	if rt.deploySafety == nil {
		return nil
	}
	seq, err := rt.deploySafety.NextDeploySequence(ctx, name)
	if err != nil {
		rt.logger.Warn("api: allocate deploy sequence failed", slog.String("error", err.Error()), slog.String("name", name))
		return nil
	}
	return &store.DeployOrder{Sequence: seq, Automatic: true, CommitSHA: commit, Before: before, CommitAt: at}
}

// finishSuperseded records a stale deploy as superseded rather than failed.
func (rt *Router) finishSuperseded(ctx context.Context, id string, deployErr error) bool {
	if rt.deploySafety == nil || !errors.Is(deployErr, deploy.ErrSuperseded) {
		return false
	}
	if _, err := rt.deploySafety.TransitionDeployAttempt(ctx, id, store.DeployAttemptStatusRunning, store.DeployAttemptStatusSuperseded, deployErr.Error()); err != nil {
		rt.logger.Error("api: mark deploy attempt superseded failed", slog.String("attempt_id", id), slog.String("error", err.Error()))
	}
	return true
}

type freezeOverrideNoteKey struct{}

// withFreezeOverrideNote carries an operator's accepted freeze override to the
// attempt row, and stops holdIfFrozen parking the deploy it already allowed.
func withFreezeOverrideNote(ctx context.Context, note string) context.Context {
	if note == "" {
		return ctx
	}
	return context.WithValue(ctx, freezeOverrideNoteKey{}, note)
}

func freezeOverrideNoteFrom(ctx context.Context) string {
	note, _ := ctx.Value(freezeOverrideNoteKey{}).(string)
	return note
}

const (
	freezeCheckFailedPrefix = "refused: the deploy freeze could not be checked,"
	serverCheckFailedPrefix = "refused: the app's server could not be checked,"
	emergencyLockRefusal    = "refused: deploys are locked by an emergency lock,"
	queueFailedPrefix       = "deferred: the deploy could not be queued behind the running one"
)

// holdCheckFailed reports whether a deploy was refused because its state could not be read or saved, so the caller retries later.
func holdCheckFailed(msg string) bool {
	return strings.HasPrefix(msg, freezeCheckFailedPrefix) || strings.HasPrefix(msg, serverCheckFailedPrefix) || strings.HasPrefix(msg, orderCheckFailedPrefix) || strings.HasPrefix(msg, queueFailedPrefix)
}

// holdIfFrozen parks an automatic git deploy during a freeze window, or while its server is offline. origin is required: it and the
// caller's actor are stored so the release after the window knows who started the deploy.
func (rt *Router) holdIfFrozen(ctx context.Context, name string, req deploy.HeldRequest, image, origin string) (bool, string) {
	// A lock refuses the push instead of holding it, so an unlock never replays it; a saved override does not apply.
	if rt.emergencyLockedNow(ctx) {
		return true, emergencyLockRefusal + " push again after it is lifted\n"
	}
	// Before the override check: a freeze override never covers a protected app.
	if !req.LostImage {
		if msg, locked := rt.lockedPushRefusal(ctx, name); locked {
			return true, msg
		}
	}
	if rt.deploySafety == nil {
		return false, ""
	}
	if freezeOverrideNoteFrom(ctx) != "" {
		return rt.holdIfNodeOffline(ctx, name, req, image, origin)
	}
	status, err := deploy.CheckFreeze(ctx, rt.deploySafety, name, time.Now())
	if err == nil && !status.Frozen {
		status = rt.composeMemberFreeze(ctx, name, status)
	}
	if err != nil {
		// An unreadable freeze must not let an unattended deploy through; the caller refuses it.
		rt.logger.Error("api: check deploy freeze failed", slog.String("error", err.Error()), slog.String("name", name))
		return true, freezeCheckFailedPrefix + " the deploy was not started\n"
	}
	if !status.Frozen {
		return rt.holdIfNodeOffline(ctx, name, req, image, origin)
	}
	req.Origin = origin
	if actor, ok := gitDeployActorFrom(ctx); ok {
		req.RequestedByType, req.RequestedBy, req.RequestedByName = actor.Type, actor.ID, actor.Name
	}
	var id string
	if req, err = rt.sealHeldBuildArgs(name, req); err == nil {
		id, err = deploy.HoldDeploy(ctx, rt.deploySafety, name, image, store.DeployAttemptSourceWebhook, req, status)
	}
	if err != nil {
		rt.logger.Error("api: hold frozen deploy failed", slog.String("error", err.Error()), slog.String("name", name))
		return true, freezeCheckFailedPrefix + " the frozen deploy could not be held\n"
	}
	return true, fmt.Sprintf("held: %s, deploy %s will run when the window ends\n", (&deploy.FrozenError{Status: status}).Error(), id)
}

// replayContext restores what a saved request carried, so a replayed override
// deploy still records its FreezeOverride reason.
func replayContext(ctx context.Context, req deploy.HeldRequest) context.Context {
	if len(req.BuildArgs) > 0 {
		ctx = withExtraBuildArgs(ctx, req.BuildArgs)
	}
	if req.FreezeNote != "" {
		ctx = withFreezeOverrideNote(ctx, req.FreezeNote)
	}
	if req.ForceFresh {
		ctx = context.WithValue(ctx, forceFreshKey{}, true)
	}
	if req.LostImage {
		ctx = context.WithValue(ctx, lostImageRebuildKey{}, true)
	}
	return withHeldBuildSettings(ctx, req.BuildSettings)
}

// OwnRelease claims a held attempt before it is marked running, so a cancel always finds it. The
// returned func lets it go.
func (rt *Router) OwnRelease(id string) func() {
	disown := rt.ownAttempt(id)
	rt.cancels.Register(id)
	return func() {
		rt.cancels.Release(id)
		disown()
	}
}

// SpawnRelease runs a released deploy in its own goroutine, which a shutdown waits for.
func (rt *Router) SpawnRelease(run func()) {
	rt.shutdown.deploys.Add(1)
	go func() {
		defer rt.shutdown.deploys.Done()
		run()
	}()
}

// ownedHandlers owns the held attempt while its replay runs and lets a cancel stop it.
func (rt *Router) ownedHandlers(in map[string]deploy.ReleaseHandler) map[string]deploy.ReleaseHandler {
	for kind, h := range in {
		in[kind] = func(ctx context.Context, a store.DeployAttempt, req deploy.HeldRequest) error {
			defer rt.OwnRelease(a.ID)()
			err := rt.runReleaseHandler(rt.cancels.Bind(ctx, a.ID), h, a, req)
			// A replay that was canceled never committed, so canceled is the outcome whatever it returned.
			if rt.finishCanceled(context.WithoutCancel(ctx), a.ID, deploy.ErrCanceled) {
				return deploy.ErrCanceled
			}
			return err
		}
	}
	return in
}

// runReleaseHandler turns a panic in a released deploy into a failed attempt.
func (rt *Router) runReleaseHandler(ctx context.Context, h deploy.ReleaseHandler, a store.DeployAttempt, req deploy.HeldRequest) (err error) {
	defer func() {
		if p := recover(); p != nil {
			rt.logger.Error("api: released deploy panicked", slog.String("attempt_id", a.ID), slog.Any("panic", p))
			err = fmt.Errorf("deploy panicked: %v", p)
		}
	}()
	return h(ctx, a, req)
}

// replayGitDeploy re-runs a held or queued webhook deploy from its saved request. attemptID is that held or queued row.
func (rt *Router) replayGitDeploy(ctx context.Context, attemptID, name string, req deploy.HeldRequest) error {
	gs, err := rt.gitSources.GetGitSource(ctx, name)
	if err != nil {
		return fmt.Errorf("load git source: %w", err)
	}
	if req.Branch != "" {
		gs.Branch = req.Branch
	}
	if req.ComposePath != "" {
		gs.ComposePath = req.ComposePath
	}
	if req, err = rt.openHeldBuildArgs(name, req); err != nil {
		return err
	}
	ctx = withRefBranch(replayContext(ctx, req), req.Branch)
	var order *store.DeployOrder
	if req.Retry != nil && req.Sequence > 0 {
		// A retry keeps its original place in the order, so it cannot overtake a newer deploy.
		order = &store.DeployOrder{Sequence: req.Sequence, Automatic: true, CommitSHA: req.CommitSHA, Before: req.Before, CommitAt: req.CommitAt}
	} else {
		order = rt.nextOrder(ctx, name, req.CommitSHA, req.Before, req.CommitAt)
	}
	if attemptID != "" && order != nil {
		rt.recordAttemptSequence(ctx, attemptID, order.Sequence)
	}
	// A released hold builds under its own row, so boot recovery needs this one marked when the deploy is done.
	ctx = withReplayAttempt(ctx, attemptID)
	return gitDeployError(rt.deployFromGitSource(ctx, name, *gs, req.CheckoutRef, req.CommitLabel, order))
}

// isSystemDeployOrigin is true for paths nobody personally starts.
func isSystemDeployOrigin(origin string) bool {
	return origin == store.DeployAttemptSourceSchedule || origin == store.DeployAttemptSourceWebhook || origin == store.DeployAttemptSourcePoll
}

// parkFreezeReleaseIfProtected files a freeze-held git deploy for approval under whoever started it.
// It returns nil to go on deploying, or a deploy sentinel that ends or defers the held attempt.
func (rt *Router) parkFreezeReleaseIfProtected(ctx context.Context, a store.DeployAttempt, req deploy.HeldRequest) error {
	env, protected, err := rt.protectedEnvironmentOf(ctx, a.ServiceName)
	if err != nil {
		return fmt.Errorf("%w: environment protection could not be checked", deploy.ErrDeferred)
	}
	// Protected parks under the requester and approval rechecks strictly; unprotected has no later check, so a gone requester stops here.
	// A removed token can never get an approval filed, so it is refused now instead of retrying every tick.
	strict := !protected || req.RequestedByType == store.PrincipalTypeToken
	ok, err := rt.requesterMayStillDeploy(ctx, a.ServiceName, req.RequestedByType, req.RequestedBy, strict, false)
	if err != nil {
		return fmt.Errorf("%w: requester access could not be checked", deploy.ErrDeferred)
	}
	if !ok {
		return errors.New(requesterLostDeployReason)
	}
	if !protected {
		return nil
	}
	actor := ApprovalActor{Type: req.RequestedByType, ID: req.RequestedBy, Name: req.RequestedByName}
	if actor.ID == "" {
		// A row held before origins were recorded cannot say who started it, whatever its source column holds.
		if req.Origin == "" {
			return errors.New("held before upgrade; trigger the deploy again so the approval knows who started it")
		}
		if !isSystemDeployOrigin(req.Origin) {
			return errors.New("deploy approval needs to know who started this deploy")
		}
		actor = SystemApprovalActor
	}
	newer, err := rt.newerPendingHold(ctx, a.ServiceName, a.StartedAt)
	if err != nil {
		return fmt.Errorf("%w: pending approvals could not be listed", deploy.ErrDeferred)
	}
	if newer {
		return deploy.ErrReleaseSuperseded
	}
	if tag, isTag := strings.CutPrefix(req.CheckoutRef, "refs/tags/"); isTag && req.CommitSHA == "" {
		// An approval must name a fixed commit, never a tag that can move; failing to pin refuses.
		gs, gerr := rt.gitSources.GetGitSource(ctx, a.ServiceName)
		if gerr != nil {
			return fmt.Errorf("%w: git source could not be loaded to pin the release tag", deploy.ErrDeferred)
		}
		token, perr := rt.resolveGitSourceDeployToken(ctx, a.ServiceName)
		var sha string
		if perr == nil {
			sha, perr = resolveReleaseTagSHA(rt.gitAuthCtx(ctx, a.ServiceName, gs.RepoURL), gs.RepoURL, tag, token)
		}
		if errors.Is(perr, errReleaseTagNotFound) {
			// A deleted tag never comes back, so deferring would retry it forever.
			return fmt.Errorf("the release tag %q no longer exists, so the deploy cannot be approved", tag)
		}
		if perr != nil || !gitSHAPattern.MatchString(sha) {
			return fmt.Errorf("%w: the release tag could not be pinned to a commit for approval", deploy.ErrDeferred)
		}
		req.CheckoutRef, req.CommitSHA = sha, sha
	}
	// From here a cancel comes too late: the approval is what can still be rejected.
	if err := rt.cancels.Commit(a.ID); err != nil {
		return err
	}
	id, status, msg := rt.holdResolvedProtected(ctx, env, a.ServiceName, req, a.Image, a.Source, actor, a.StartedAt)
	switch status {
	case http.StatusAccepted:
		return &deploy.ParkedError{ApprovalID: id}
	case http.StatusServiceUnavailable:
		return fmt.Errorf("%w: %s", deploy.ErrDeferred, strings.TrimSpace(msg))
	}
	return errors.New(strings.TrimSpace(msg))
}

// ReleaseHandlers replays held deploys; cmd/levelrail wires them into a
// deploy.Releaser.
func (rt *Router) ReleaseHandlers() map[string]deploy.ReleaseHandler {
	return rt.ownedHandlers(map[string]deploy.ReleaseHandler{
		deploy.HeldKindGit: func(ctx context.Context, a store.DeployAttempt, req deploy.HeldRequest) error {
			// A freeze release (status held) skipped the protection gate, so it needs approval now.
			if a.Status == store.DeployAttemptStatusHeld {
				if err := rt.parkFreezeReleaseIfProtected(ctx, a, req); err != nil {
					return err
				}
				if err := rt.chargeWaitedDeploy(ctx, a, req); err != nil {
					return err
				}
			}
			// A compose replay applies inside the held attempt, so its outcome is the real one.
			live := rt.connectedComposePath(ctx, a.ServiceName)
			if a.Status == store.DeployAttemptStatusAwaitingApproval && req.ComposePath == "" && live != "" {
				return errors.New("the approval does not name a compose file, push again so the file can be approved")
			}
			if req.ComposePath != "" || live != "" {
				ctx = withAdoptedAttempt(ctx, a.ID)
			}
			// Approved means approved with these profiles; a queued or freeze released run reads the current ones.
			if a.Status == store.DeployAttemptStatusAwaitingApproval {
				ctx = withPinnedProfiles(ctx, req.Profiles)
			}
			return rt.replayGitDeploy(ctx, a.ID, a.ServiceName, req)
		},
		deploy.HeldKindPush: func(ctx context.Context, a store.DeployAttempt, req deploy.HeldRequest) error {
			return rt.replayGitPush(ctx, a, req)
		},
		// Older versions parked a queued build as held after a restart. It may have deployed already, so it is never rerun.
		// A build that waits for its server does not come here: HeldDeployGate moves it to the queue.
		deploy.HeldKindBuild: func(context.Context, store.DeployAttempt, deploy.HeldRequest) error {
			return errors.New(store.DeployErrorInterrupted)
		},
		deploy.HeldKindCompose: func(ctx context.Context, a store.DeployAttempt, req deploy.HeldRequest) error {
			return rt.replayHeldCompose(ctx, a.ServiceName, a.ID, req)
		},
		deploy.HeldKindImage: func(ctx context.Context, a store.DeployAttempt, req deploy.HeldRequest) error {
			if a.Status == store.DeployAttemptStatusHeld && req.NodeWait != nil && req.RequestedBy != "" {
				return rt.releaseWaitingImage(ctx, a, req)
			}
			if a.Status == store.DeployAttemptStatusHeld {
				_, held, err := rt.protectedEnvironmentOf(ctx, a.ServiceName)
				if err != nil {
					return fmt.Errorf("%w: the approval rules could not be checked", deploy.ErrDeferred)
				}
				if held {
					return errors.New("deploys to this app need approval now; deploy the image again so it can be approved")
				}
			}
			existing, err := rt.apps.GetDesiredService(ctx, a.ServiceName)
			if err != nil {
				return fmt.Errorf("load app: %w", err)
			}
			refusal, contractDone := rt.envContractDeployRefusal(ctx, existing, appEventActorSystem)
			if refusal != "" {
				return errors.New(refusal)
			}
			t := rt.imageTrigger(ctx, *existing, false, "Released")
			t.Automatic = true
			t.Locks = rt.deployPublishLocks()
			t.BeforeSave = func(context.Context) error { return rt.cancels.Commit(a.ID) }
			if _, err = t.Deploy(ctx, *existing, req.Image); err != nil {
				return err
			}
			contractDone()
			return nil
		},
	})
}

type freezeWindowResource struct {
	ID       string `json:"id,omitempty"`
	Cron     string `json:"cron"`
	Duration string `json:"duration"`
	Timezone string `json:"timezone,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Scope    string `json:"scope,omitempty"`
}

type freezeStatusResource struct {
	Frozen bool       `json:"frozen"`
	Until  *time.Time `json:"until,omitempty"`
	Reason string     `json:"reason,omitempty"`
}

type deployFreezeResource struct {
	Windows []freezeWindowResource `json:"windows"`
	// Inherited are the global windows that also apply to an app.
	Inherited []freezeWindowResource `json:"inherited,omitempty"`
	Status    freezeStatusResource   `json:"status"`
}

type putDeployFreezeRequest struct {
	Windows []freezeWindowResource `json:"windows"`
}

func toFreezeWindowResources(ws []store.DeployFreezeWindow) []freezeWindowResource {
	out := make([]freezeWindowResource, 0, len(ws))
	for _, w := range ws {
		out = append(out, freezeWindowResource{ID: w.ID, Cron: w.Cron, Duration: w.Duration.String(), Timezone: w.Timezone, Reason: w.Reason, Scope: w.Scope})
	}
	return out
}

func deployFreezeView(own, inherited []store.DeployFreezeWindow) deployFreezeResource {
	all := append(append([]store.DeployFreezeWindow{}, own...), inherited...)
	st := deploy.ActiveFreeze(all, time.Now())
	res := deployFreezeResource{Windows: toFreezeWindowResources(own), Status: freezeStatusResource{Frozen: st.Frozen, Reason: st.Reason}}
	if len(inherited) > 0 {
		res.Inherited = toFreezeWindowResources(inherited)
	}
	if st.Frozen {
		until := st.Until.UTC()
		res.Status.Until = &until
	}
	return res
}

func (rt *Router) loadFreeze(ctx context.Context, name string) ([]store.DeployFreezeWindow, []store.DeployFreezeWindow, error) {
	var own []store.DeployFreezeWindow
	if name != "" {
		var err error
		if own, err = rt.deploySafety.ListDeployFreezeWindows(ctx, store.DeployFreezeScopeApp(name)); err != nil {
			return nil, nil, err
		}
	}
	global, err := rt.deploySafety.ListDeployFreezeWindows(ctx, store.DeployFreezeScopeGlobal, store.DeployFreezeScopeVacation)
	return own, global, err
}

// handleGetAppDeployFreeze returns the windows when deploys to an app are blocked.
//
// handleGetAppDeployFreeze handles GET /api/v1/apps/{name}/deploy-freeze.
func (rt *Router) handleGetAppDeployFreeze(w http.ResponseWriter, r *http.Request) {
	name, ok := rt.freezeApp(w, r)
	if !ok {
		return
	}
	own, global, err := rt.loadFreeze(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: get deploy freeze failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, deployFreezeView(own, global))
}

// handlePutAppDeployFreeze sets the windows when deploys to an app are blocked.
//
// handlePutAppDeployFreeze handles PUT /api/v1/apps/{name}/deploy-freeze:
// replaces the app's windows; an empty list clears them.
func (rt *Router) handlePutAppDeployFreeze(w http.ResponseWriter, r *http.Request) {
	name, ok := rt.freezeApp(w, r)
	if !ok {
		return
	}
	rt.putFreeze(w, r, store.DeployFreezeScopeApp(name), name)
}

// handleGetGlobalDeployFreeze handles GET /api/v1/settings/deploy-freeze.
func (rt *Router) handleGetGlobalDeployFreeze(w http.ResponseWriter, r *http.Request) {
	if rt.deploySafety == nil {
		writeError(w, http.StatusNotImplemented, "deploy freeze windows are not configured on this control plane")
		return
	}
	_, global, err := rt.loadFreeze(r.Context(), "")
	if err != nil {
		rt.internalError(w, "api: get global deploy freeze failed", err)
		return
	}
	writeJSON(w, http.StatusOK, deployFreezeView(global, nil))
}

// handlePutGlobalDeployFreeze handles PUT /api/v1/settings/deploy-freeze.
func (rt *Router) handlePutGlobalDeployFreeze(w http.ResponseWriter, r *http.Request) {
	if rt.deploySafety == nil {
		writeError(w, http.StatusNotImplemented, "deploy freeze windows are not configured on this control plane")
		return
	}
	rt.putFreeze(w, r, store.DeployFreezeScopeGlobal, "")
}

func (rt *Router) freezeApp(w http.ResponseWriter, r *http.Request) (string, bool) {
	if rt.deploySafety == nil {
		writeError(w, http.StatusNotImplemented, "deploy freeze windows are not configured on this control plane")
		return "", false
	}
	name := r.PathValue("name")
	if _, err := rt.apps.GetDesiredService(r.Context(), name); err != nil {
		if errors.Is(err, store.ErrServiceNotFound) {
			writeError(w, http.StatusNotFound, "app not found")
			return "", false
		}
		rt.internalError(w, "api: deploy freeze: load app failed", err, slog.String("name", name))
		return "", false
	}
	return name, true
}

func (rt *Router) putFreeze(w http.ResponseWriter, r *http.Request, scope, name string) {
	var req putDeployFreezeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	windows := make([]store.DeployFreezeWindow, 0, len(req.Windows))
	for i, in := range req.Windows {
		d, err := time.ParseDuration(in.Duration)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("windows[%d].duration: %v", i, err))
			return
		}
		win := store.DeployFreezeWindow{Cron: strings.TrimSpace(in.Cron), Duration: d, Timezone: strings.TrimSpace(in.Timezone), Reason: strings.TrimSpace(in.Reason)}
		if err := deploy.ValidateFreezeWindow(win); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("windows[%d]: %v", i, err))
			return
		}
		windows = append(windows, win)
	}
	if _, err := rt.deploySafety.ReplaceDeployFreezeWindows(r.Context(), scope, windows); err != nil {
		rt.internalError(w, "api: save deploy freeze failed", err, slog.String("scope", scope))
		return
	}
	own, global, err := rt.loadFreeze(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: reload deploy freeze failed", err, slog.String("scope", scope))
		return
	}
	if name == "" {
		own, global = global, nil
	}
	writeJSON(w, http.StatusOK, deployFreezeView(own, global))
}
