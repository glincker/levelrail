package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// DeployQueueStore is the store surface for queued and canceled deploys.
// *store.DB satisfies this structurally.
type DeployQueueStore interface {
	ListQueuedDeployAttempts(ctx context.Context) ([]store.DeployAttempt, error)
	ListRunningDeployAttempts(ctx context.Context) ([]store.DeployAttempt, error)
	StartQueuedDeployAttempt(ctx context.Context, id string, now time.Time) (bool, error)
	FinishRunningDeployAttempt(ctx context.Context, id, status string, finishedAt time.Time, errMsg string) (bool, error)
	CancelDeployAttempt(ctx context.Context, id, from, by string, now time.Time) (bool, error)
	CancelOrphanedDeployAttempt(ctx context.Context, id, by string, now time.Time) (bool, error)
	SupersedeQueuedDeployAttempt(ctx context.Context, id, by string, now time.Time) (bool, error)
	GetServiceCancelSuperseded(ctx context.Context, name string) (bool, error)
	SetServiceCancelSuperseded(ctx context.Context, name string, enabled bool) error
}

type adoptedAttemptKey struct{}

// withAdoptedAttempt makes the next beginBuildDeployAttempt reuse an existing
// attempt row (a queued deploy that just started) instead of minting one.
func withAdoptedAttempt(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, adoptedAttemptKey{}, id)
}

type startReleaseKey struct{}

// withStartRelease hands the deploy the func that ends its "starting" mark,
// called once its attempt row exists and counts as running.
func withStartRelease(ctx context.Context, release func()) context.Context {
	return context.WithValue(ctx, startReleaseKey{}, release)
}

func releaseStartMark(ctx context.Context) {
	if release, ok := ctx.Value(startReleaseKey{}).(func()); ok {
		release()
	}
}

func adoptedAttemptID(ctx context.Context) (string, bool) {
	id, ok := ctx.Value(adoptedAttemptKey{}).(string)
	return id, ok && id != ""
}

// deployBlocker reports whether a new deploy of name must wait; a failed read
// means wait, and the drain timer retries what was queued. The caller holds
// buildStartMu so the answer and the row insert are one step.
func (rt *Router) deployBlocker(ctx context.Context, name string) bool {
	running, err := rt.deploySafety.ListRunningDeployAttempts(ctx)
	if err != nil {
		rt.logger.Error("api: deploy queue: list running attempts failed", slog.String("error", err.Error()), slog.String("name", name))
		return true
	}
	if rt.startingDeploys[name] > 0 {
		return true
	}
	total := len(running)
	for _, n := range rt.startingDeploys {
		total += n
	}
	for _, a := range running {
		if a.ServiceName == name {
			return true
		}
	}
	queued, err := rt.deploySafety.ListQueuedDeployAttempts(ctx)
	if err != nil {
		rt.logger.Error("api: deploy queue: list queued attempts failed", slog.String("error", err.Error()), slog.String("name", name))
		return true
	}
	for _, a := range queued {
		// A newer deploy never waits for a bulk rebuild, it supersedes it.
		if a.ServiceName == name && !retryWaiting(a, time.Now()) && !isBulkRebuild(a) {
			return true
		}
	}
	if limit := rt.deployCap(ctx); limit > 0 && total >= limit {
		return true
	}
	return rt.projectBuildFull(ctx, name, rt.runningApps(attemptApps(running)))
}

func attemptApps(as []store.DeployAttempt) []string {
	out := make([]string, 0, len(as))
	for _, a := range as {
		out = append(out, a.ServiceName)
	}
	return out
}

// queueIfBusy parks a webhook deploy behind a running one, or refuses it with a retryable status when
// it cannot be parked. When not handled, the returned release must be called once the deploy has recorded
// its attempt, so the fetch window still counts as busy for concurrent requests.
func (rt *Router) queueIfBusy(ctx context.Context, name string, gs store.GitSource, req deploy.HeldRequest, image string) (handled bool, status int, msg string, release func()) {
	release = func() {}
	// A compose source queues in deployComposeFromGitSource, under its app name.
	if rt.deploySafety == nil || len(gs.Services) > 0 || gs.ComposePath != "" {
		return false, 0, "", release
	}
	rt.buildStartMu.Lock()
	defer rt.buildStartMu.Unlock()
	blocked := rt.buildsHeld(ctx) || rt.deployBlocker(ctx, name)
	if !blocked {
		rt.startingDeploys[name]++
		var once sync.Once
		return false, 0, "", func() {
			once.Do(func() {
				rt.buildStartMu.Lock()
				defer rt.buildStartMu.Unlock()
				if rt.startingDeploys[name]--; rt.startingDeploys[name] <= 0 {
					delete(rt.startingDeploys, name)
				}
			})
		}
	}
	existing, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		rt.logger.Error("api: deploy queue: load app failed", slog.String("error", err.Error()), slog.String("name", name))
		return true, http.StatusServiceUnavailable, queueFailedPrefix + ", retry later\n", release
	}
	id, err := rt.enqueueDeploy(ctx, *existing, store.DeployAttemptSourceWebhook, image, req)
	if err != nil {
		rt.logger.Error("api: deploy queue: enqueue failed", slog.String("error", err.Error()), slog.String("name", name))
		return true, http.StatusServiceUnavailable, queueFailedPrefix + ", retry later\n", release
	}
	return true, http.StatusAccepted, fmt.Sprintf("queued: deploy %s will run when the app's current deploy finishes\n", id), release
}

// enqueueDeploy saves a queued attempt for hr and supersedes older queued
// deploys of the same branch when the app opted in. The caller holds buildStartMu.
func (rt *Router) enqueueDeploy(ctx context.Context, svc store.DesiredService, source, image string, hr deploy.HeldRequest) (string, error) {
	id, err := rt.saveQueuedDeploy(ctx, svc, source, image, hr)
	if err != nil {
		return "", err
	}
	rt.supersedeQueued(ctx, svc.Name, id, hr.Branch)
	rt.supersedeRebuilds(ctx, svc.Name, id)
	rt.supersedeWaiting(ctx, svc.Name, id, hr.Branch)
	return id, nil
}

// saveQueuedDeploy saves the queued attempt row only, for a caller that must never supersede another deploy.
func (rt *Router) saveQueuedDeploy(ctx context.Context, svc store.DesiredService, source, image string, hr deploy.HeldRequest) (string, error) {
	hr, err := rt.sealHeldBuildArgs(svc.Name, hr)
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(hr)
	if err != nil {
		return "", fmt.Errorf("marshal queued request: %w", err)
	}
	id, err := store.NewDeployAttemptID()
	if err != nil {
		return "", err
	}
	now := time.Now()
	meta := commitMetaFrom(withRefBranch(ctx, hr.Branch))
	if err := rt.deployAttempts.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: id, ServiceName: svc.Name, Image: image, CommitSHA: hr.CommitSHA, Source: source,
		Status: store.DeployAttemptStatusQueued, StartedAt: now, QueuedAt: &now,
		Snapshot: store.NewDeployAttemptSnapshot(svc), HeldRequest: string(payload),
		Branch: meta.Branch, CommitMessage: meta.Message, Author: meta.Author,
		RerunOf: rerunOfFrom(ctx),
	}); err != nil {
		return "", fmt.Errorf("save queued deploy attempt: %w", err)
	}
	return id, nil
}

// supersedeQueued replaces older queued deploys of branch with newID. Only
// queued rows move: a deploy that already started is never auto-canceled.
func (rt *Router) supersedeQueued(ctx context.Context, name, newID, branch string) {
	if !rt.cancelsSuperseded(ctx, name, branch) {
		return
	}
	queued, err := rt.deploySafety.ListQueuedDeployAttempts(ctx)
	if err != nil {
		rt.logger.Warn("api: deploy queue: list queued for supersede failed", slog.String("error", err.Error()), slog.String("name", name))
		return
	}
	for _, old := range queued {
		if old.ID == newID || old.ServiceName != name || queuedBranch(old) != branch {
			continue
		}
		if _, err := rt.deploySafety.SupersedeQueuedDeployAttempt(ctx, old.ID, newID, time.Now()); err != nil {
			rt.logger.Warn("api: deploy queue: supersede failed", slog.String("attempt_id", old.ID), slog.String("error", err.Error()))
		}
	}
}

// cancelsSuperseded reports whether a newer deploy of branch may replace older ones of name.
func (rt *Router) cancelsSuperseded(ctx context.Context, name, branch string) bool {
	if branch == "" {
		return false
	}
	on, err := rt.deploySafety.GetServiceCancelSuperseded(ctx, name)
	// A compose app has no service row; supersedeComposeQueued covers it.
	if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
		rt.logger.Warn("api: deploy queue: read cancel_superseded failed", slog.String("error", err.Error()), slog.String("name", name))
	}
	return err == nil && on
}

func queuedRequest(a store.DeployAttempt) (deploy.HeldRequest, bool) {
	var hr deploy.HeldRequest
	if a.HeldRequest == "" || json.Unmarshal([]byte(a.HeldRequest), &hr) != nil {
		return hr, false
	}
	return hr, true
}

func queuedBranch(a store.DeployAttempt) string {
	hr, _ := queuedRequest(a)
	return hr.Branch
}

// enqueueManualBuild queues a manual build behind the app's current deploy.
// The caller holds buildStartMu.
func (rt *Router) enqueueManualBuild(ctx context.Context, existing store.DesiredService, req triggerBuildRequest, buildReq deploy.Request, freezeNote string, allowPrivate bool) (triggerBuildResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return triggerBuildResponse{}, fmt.Errorf("marshal build request: %w", err)
	}
	hr := deploy.HeldRequest{
		Kind: deploy.HeldKindBuild, Build: body, AllowPrivateRepoAuth: allowPrivate,
		FreezeNote: freezeNote, CommitLabel: req.Ref,
	}
	if req.Build.Type != spec.BuildImage {
		hr.Branch = req.Ref
	}
	source := store.DeployAttemptSourceManual
	if req.UploadHash != "" || strings.HasPrefix(req.RepoURL, inlineURLPrefix) {
		source = store.DeployAttemptSourceUpload
	}
	id, err := rt.enqueueDeploy(ctx, existing, source, buildReq.ImageRepo+":"+buildReq.CommitSHA, hr)
	if err != nil {
		return triggerBuildResponse{}, err
	}
	resp := triggerBuildResponse{ID: id, Status: store.DeployAttemptStatusQueued}
	if attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, existing.Name); err == nil {
		for _, a := range attempts {
			if a.ID == id {
				w := rt.waitFor(ctx, a, attempts)
				resp.QueuePosition, resp.WaitReason = w.Position, w.Reason
			}
		}
	}
	return resp, nil
}

// DrainDeployQueue starts every queued deploy that is no longer blocked. It
// runs after each deploy finishes and on a timer, so a queue survives restarts.
func (rt *Router) DrainDeployQueue(ctx context.Context) {
	if rt.deploySafety == nil || rt.shutdown.isDraining() {
		return
	}
	rt.buildStartMu.Lock()
	started := rt.startQueued(ctx)
	rt.buildStartMu.Unlock()
	for _, a := range started {
		rt.shutdown.deploys.Add(1)
		go rt.runQueued(a) //nolint:gosec // queued deploys outlive any request
	}
}

func (rt *Router) startQueued(ctx context.Context) []store.DeployAttempt {
	// Every queued attempt is a build, so a held queue starts none of them.
	if rt.buildsHeld(ctx) {
		return nil
	}
	queued, err := rt.deploySafety.ListQueuedDeployAttempts(ctx)
	if err != nil || len(queued) == 0 {
		if err != nil {
			rt.logger.Error("api: deploy queue: list queued failed", slog.String("error", err.Error()))
		}
		return nil
	}
	running, err := rt.deploySafety.ListRunningDeployAttempts(ctx)
	if err != nil {
		rt.logger.Error("api: deploy queue: list running failed", slog.String("error", err.Error()))
		return nil
	}
	busy := map[string]bool{}
	total := len(running)
	for _, a := range running {
		busy[a.ServiceName] = true
	}
	rebuilds := bulkRebuildApps(running)
	// Other deploys take free slots first.
	slices.SortStableFunc(queued, rebuildsLast)
	for name, n := range rt.startingDeploys {
		busy[name] = true
		total += n
	}
	var started []store.DeployAttempt
	for _, a := range queued {
		if hr, ok := queuedRequest(a); ok && hr.Retry != nil {
			// A retry yields to any newer deploy and never holds the app's slot while it backs off.
			if rt.retryObsolete(ctx, a) || retryWaiting(a, time.Now()) {
				continue
			}
			// Approval rules may have changed while it waited; a retry never mints an approval.
			if why := rt.retryStartRefusal(ctx, a); why != "" {
				rt.logger.Info("api: deploy retry: dropped", slog.String("attempt_id", a.ID), slog.String("name", a.ServiceName), slog.String("why", why))
				if moved, err := rt.deploySafety.CancelDeployAttempt(ctx, a.ID, store.DeployAttemptStatusQueued, "auto-retry", time.Now()); err == nil && moved {
					rt.dropRetry(ctx, a)
				}
				continue
			}
		}
		bulk := isBulkRebuild(a)
		if bulk && rt.dropRefusedRebuild(ctx, a) {
			continue
		}
		if busy[a.ServiceName] || (bulk && rt.rebuildSlotsFull(ctx, a.ServiceName, rebuilds)) {
			continue
		}
		if limit := rt.deployCap(ctx); limit > 0 && total >= limit {
			break
		}
		if rt.queuedFrozen(ctx, a) {
			busy[a.ServiceName] = true
			continue
		}
		if rt.projectBuildFull(ctx, a.ServiceName, append(rt.runningApps(attemptApps(running)), attemptApps(started)...)) {
			continue
		}
		if rt.dropUnapprovedQueued(ctx, a) {
			continue
		}
		moved, err := rt.deploySafety.StartQueuedDeployAttempt(ctx, a.ID, time.Now())
		if err != nil || !moved {
			if err != nil {
				rt.logger.Error("api: deploy queue: start failed", slog.String("attempt_id", a.ID), slog.String("error", err.Error()))
			}
			continue
		}
		busy[a.ServiceName] = true
		total++
		if bulk {
			rebuilds = append(rebuilds, a.ServiceName)
		}
		started = append(started, a)
	}
	return started
}

// dropUnapprovedQueued ends a queued deploy whose app came under approval while it waited and
// reports whether it must not start now. An approved deploy is replayed and never queued.
func (rt *Router) dropUnapprovedQueued(ctx context.Context, a store.DeployAttempt) bool {
	_, held, err := rt.protectedEnvironmentOf(ctx, a.ServiceName)
	if err != nil {
		rt.logger.Warn("api: deploy queue: approval check failed, keeping deploy queued", slog.String("attempt_id", a.ID), slog.String("name", a.ServiceName), slog.String("error", err.Error()))
		return true
	}
	if !held {
		return false
	}
	const why = "needs deploy approval"
	rt.logger.Info("api: deploy queue: dropped", slog.String("attempt_id", a.ID), slog.String("name", a.ServiceName), slog.String("why", why))
	moved, err := rt.deploySafety.CancelDeployAttempt(ctx, a.ID, store.DeployAttemptStatusQueued, why, time.Now())
	if err != nil {
		rt.logger.Warn("api: deploy queue: cancel failed", slog.String("attempt_id", a.ID), slog.String("error", err.Error()))
	} else if moved {
		rt.recordWebhookDeliveryOutcome(ctx, a.ID, store.DeployAttemptStatusCanceled, why)
	}
	return true
}

const queuedFreezeUnreadableReason = "waiting: the deploy freeze could not be read, retrying"

func (rt *Router) queuedFrozen(ctx context.Context, a store.DeployAttempt) bool {
	// A protected app keeps its queued deploy waiting; the wait reason names the protection.
	if rt.emergencyLockedNow(ctx) || rt.attemptLockError(ctx, a) != nil {
		return true
	}
	if hr, ok := queuedRequest(a); ok && hr.FreezeNote != "" {
		return false
	}
	frozen, _, err := rt.freezeCheck(ctx, a.ServiceName)
	if err != nil {
		// An unreadable freeze keeps the item queued, the next drain retries.
		rt.logger.Warn("api: deploy queue: freeze state unreadable, keeping deploy queued", slog.String("attempt_id", a.ID), slog.String("name", a.ServiceName), slog.String("error", err.Error()))
		if a.Reason != queuedFreezeUnreadableReason {
			// Once per item: the next drain sees the stored reason and skips the write.
			if rerr := rt.deploySafety.SetDeployAttemptReason(ctx, a.ID, queuedFreezeUnreadableReason); rerr != nil {
				rt.logger.Warn("api: deploy queue: record queued reason failed", slog.String("attempt_id", a.ID), slog.String("error", rerr.Error()))
			}
		}
		return true
	}
	if frozen {
		return true
	}
	return rt.composeMemberFreeze(ctx, a.ServiceName, deploy.FreezeStatus{}).Frozen
}

// runQueued executes a queued deploy that startQueued already moved to running.
func (rt *Router) runQueued(a store.DeployAttempt) {
	defer rt.shutdown.deploys.Done()
	defer rt.ownAttempt(a.ID)()
	ctx := withAdoptedAttempt(context.Background(), a.ID) //nolint:gosec // a queued deploy outlives any request
	err := rt.replayQueuedSafely(ctx, a)
	if rt.settleWaitingBuild(ctx, a, err) {
		rt.cancels.Release(a.ID)
		rt.DrainDeployQueue(ctx)
		return
	}
	status, msg := store.DeployAttemptStatusSucceeded, ""
	if err != nil {
		status, msg = store.DeployAttemptStatusFailed, err.Error()
		rt.logger.Warn("api: deploy queue: queued deploy failed", slog.String("attempt_id", a.ID), slog.String("name", a.ServiceName), slog.String("error", msg))
	}
	if _, ferr := rt.deploySafety.FinishRunningDeployAttempt(ctx, a.ID, status, time.Now(), msg); ferr != nil {
		rt.logger.Error("api: deploy queue: finish queued deploy failed", slog.String("attempt_id", a.ID), slog.String("error", ferr.Error()))
	}
	rt.recordWebhookDeliveryOutcome(ctx, a.ID, status, msg)
	rt.cancels.Release(a.ID)
	rt.DrainDeployQueue(ctx)
}

// replayQueuedSafely turns a panic in a detached deploy into a failed attempt.
func (rt *Router) replayQueuedSafely(ctx context.Context, a store.DeployAttempt) (err error) {
	defer func() {
		if p := recover(); p != nil {
			rt.logger.Error("api: deploy queue: queued deploy panicked", slog.String("attempt_id", a.ID), slog.Any("panic", p))
			err = fmt.Errorf("deploy panicked: %v", p)
		}
	}()
	return rt.replayQueued(ctx, a)
}

func (rt *Router) replayQueued(ctx context.Context, a store.DeployAttempt) error {
	hr, ok := queuedRequest(a)
	if !ok {
		return errors.New("queued request unreadable")
	}
	switch hr.Kind {
	case deploy.HeldKindGit:
		return rt.replayGitDeploy(ctx, a.ID, a.ServiceName, hr)
	case deploy.HeldKindBuild:
		if hr.NodeWait != nil {
			return rt.releaseWaitingBuild(ctx, a, hr)
		}
		return rt.replayManualBuild(ctx, a.ServiceName, hr)
	default:
		return fmt.Errorf("no queue handler for %q", hr.Kind)
	}
}

func (rt *Router) replayManualBuild(ctx context.Context, name string, hr deploy.HeldRequest) error {
	ctx = withHeldBuildSettings(ctx, hr.BuildSettings)
	if rt.builder == nil {
		return errors.New("manual build trigger is not configured on this control plane")
	}
	hr, err := rt.openHeldBuildArgs(name, hr)
	if err != nil {
		return err
	}
	var req triggerBuildRequest
	if err := json.Unmarshal(hr.Build, &req); err != nil {
		return fmt.Errorf("decode queued build request: %w", err)
	}
	existing, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return fmt.Errorf("load app: %w", err)
	}
	buildType := req.Build.Type
	if buildType == "" {
		buildType = spec.BuildDockerfile
	}
	ctx = withRerunOf(ctx, req.RerunOf)
	buildReq := rt.manualBuildRequestFor(ctx, name, *existing, req, buildType)
	if err := rt.applyStoredStaticSettings(ctx, name, req, buildType, &buildReq); err != nil {
		return err
	}
	rt.applyAppBuildSettings(ctx, name, &buildReq)
	buildReq.ProxyAuthorizer = rt.proxyScopeAuthorizer(name)
	source := store.DeployAttemptSourceManual
	if req.UploadHash != "" {
		source = store.DeployAttemptSourceUpload
		if st := rt.uploadStore(); st != nil {
			if m, gerr := st.Get(name, req.UploadHash); gerr == nil {
				ctx = withUploadCommitMeta(ctx, m)
			}
		}
	}
	if strings.HasPrefix(req.RepoURL, inlineURLPrefix) {
		source = store.DeployAttemptSourceUpload
		if m, ok := rt.inlineMetaFor(ctx, name, req.RepoURL); ok {
			ctx = withInlineCommitMeta(ctx, m)
		}
	}
	run := rt.beginManualBuild(ctx, *existing, buildReq, buildType, source, req.DetectedFramework, hr.FreezeNote, hr.AllowPrivateRepoAuth)
	run.repoURL, run.ref, run.fromCache = req.RepoURL, req.Ref, req.FromCache
	rt.runManualBuild(run)
	return nil
}

// drainAfterFinish releases a finished deploy's cancel handle and lets the
// next queued deploy start.
func (rt *Router) drainAfterFinish(ctx context.Context, id string) {
	rt.cancels.Release(id)
	rt.DrainDeployQueue(ctx)
}

// finishCanceled records a build that failed because an operator canceled it
// as canceled rather than failed. It reports whether it handled the attempt.
func (rt *Router) finishCanceled(ctx context.Context, id string, deployErr error) bool {
	by, ok := rt.cancels.Canceled(id)
	if !ok || deployErr == nil || rt.deploySafety == nil {
		return false
	}
	if newID, superseded := strings.CutPrefix(by, supersededByPrefix); superseded {
		rt.finishSupersededWaiting(ctx, id, newID)
		return true
	}
	if _, err := rt.deploySafety.CancelDeployAttempt(ctx, id, store.DeployAttemptStatusRunning, by, time.Now()); err != nil {
		rt.logger.Error("api: record canceled deploy failed", slog.String("attempt_id", id), slog.String("error", err.Error()))
	}
	return true
}

// waitState is what a queued or held deploy is waiting on.
type waitState struct {
	Position  int
	Reason    string
	BlockedBy string
}

// waitFor computes the wait state of a queued or held attempt from its app's attempts.
func (rt *Router) waitFor(ctx context.Context, a store.DeployAttempt, app []store.DeployAttempt) waitState {
	switch a.Status {
	case store.DeployAttemptStatusHeld:
		if err := rt.attemptLockError(ctx, a); err != nil {
			return waitState{Reason: err.Error()}
		}
		if hr, ok := queuedRequest(a); ok && hr.NodeWait != nil {
			return waitState{Reason: nodeWaitReason(*hr.NodeWait)}
		}
		return waitState{Reason: heldWaitReason(a.Reason)}
	case store.DeployAttemptStatusQueued:
		if err := rt.attemptLockError(ctx, a); err != nil {
			return waitState{Reason: err.Error()}
		}
		if hr, ok := queuedRequest(a); ok && retryWaiting(a, time.Now()) {
			return waitState{Reason: "retrying at " + hr.Retry.NextAt.UTC().Format(time.RFC3339)}
		}
	default:
		return waitState{}
	}
	var frozenUntil string
	var frozen bool
	if rt.deploySafety != nil && (!queuedFreezeExempt(a) || rt.emergencyLockedNow(ctx)) {
		if st, err := deploy.CheckFreeze(ctx, rt.deploySafety, a.ServiceName, time.Now()); err == nil && st.Frozen {
			frozen = true
			if !st.Until.IsZero() {
				frozenUntil = st.Until.UTC().Format(time.RFC3339)
			}
		}
	}
	full := false
	if limit := rt.deployCap(ctx); limit > 0 && rt.deploySafety != nil {
		if running, err := rt.deploySafety.ListRunningDeployAttempts(ctx); err == nil {
			full = len(running) >= limit
		}
	}
	if !full && rt.deploySafety != nil {
		if running, err := rt.deploySafety.ListRunningDeployAttempts(ctx); err == nil {
			full = rt.projectBuildFull(ctx, a.ServiceName, rt.runningApps(attemptApps(running)))
		}
	}
	if !full && isBulkRebuild(a) && rt.deploySafety != nil {
		if running, err := rt.deploySafety.ListRunningDeployAttempts(ctx); err == nil {
			full = rt.rebuildSlotsFull(ctx, a.ServiceName, bulkRebuildApps(running))
		}
	}
	w := computeWait(a, app, frozen, frozenUntil, full)
	if st, _ := rt.buildQueueState(ctx); st.State != store.BuildQueueRunning && w.BlockedBy == "" {
		w.Reason = buildQueueWaitReason(st)
	}
	return w
}

func queuedFreezeExempt(a store.DeployAttempt) bool {
	hr, ok := queuedRequest(a)
	return ok && hr.FreezeNote != ""
}

// computeWait is the pure core of waitFor: queued attempts of one app are a
// FIFO line, the head waits on a freeze, the running deploy or capacity.
func computeWait(a store.DeployAttempt, app []store.DeployAttempt, frozen bool, frozenUntil string, capacityFull bool) waitState {
	var line []store.DeployAttempt
	running := ""
	for _, o := range app {
		switch o.Status {
		case store.DeployAttemptStatusQueued:
			line = append(line, o)
		case store.DeployAttemptStatusRunning:
			running = o.ID
		}
	}
	sortQueued(line)
	pos := 0
	for i, o := range line {
		if o.ID == a.ID {
			pos = i + 1
		}
	}
	w := waitState{Position: pos}
	switch {
	case pos > 1:
		w.BlockedBy = line[pos-2].ID
		w.Reason = "waiting for #" + w.BlockedBy
	case frozen && frozenUntil != "":
		w.Reason = "freeze window until " + frozenUntil
	case frozen:
		w.Reason = "freeze window"
	case running != "":
		w.BlockedBy = running
		w.Reason = "waiting for #" + running
	case capacityFull:
		w.Reason = "waiting for build capacity"
	default:
		w.Reason = "starting"
	}
	return w
}

func sortQueued(line []store.DeployAttempt) {
	at := func(a store.DeployAttempt) time.Time {
		if a.QueuedAt != nil {
			return *a.QueuedAt
		}
		return a.StartedAt
	}
	sort.SliceStable(line, func(i, j int) bool { return at(line[i]).Before(at(line[j])) })
}

func heldWaitReason(reason string) string {
	rest := strings.TrimPrefix(reason, store.DeployReasonFrozen)
	if rest == reason {
		return reason
	}
	return "freeze window" + rest
}

// deploymentWaits computes the wait state of every queued or held deployment
// in rows with two queries, however many apps they span.
func (rt *Router) deploymentWaits(ctx context.Context, rows []store.Deployment) map[string]waitState {
	if rt.deploySafety == nil {
		return nil
	}
	need := false
	for _, d := range rows {
		if s := d.Attempt.Status; s == store.DeployAttemptStatusQueued || s == store.DeployAttemptStatusHeld {
			need = true
			break
		}
	}
	if !need {
		return nil
	}
	byApp := map[string][]store.DeployAttempt{}
	if queued, err := rt.deploySafety.ListQueuedDeployAttempts(ctx); err == nil {
		for _, a := range queued {
			byApp[a.ServiceName] = append(byApp[a.ServiceName], a)
		}
	}
	if running, err := rt.deploySafety.ListRunningDeployAttempts(ctx); err == nil {
		for _, a := range running {
			byApp[a.ServiceName] = append(byApp[a.ServiceName], a)
		}
	}
	out := map[string]waitState{}
	for _, d := range rows {
		a := d.Attempt
		if a.Status == store.DeployAttemptStatusQueued || a.Status == store.DeployAttemptStatusHeld {
			out[a.ID] = rt.waitFor(ctx, a, byApp[a.ServiceName])
		}
	}
	return out
}

func applyDeploymentWait(res *deploymentResource, w waitState) {
	if w.Position > 0 {
		res.QueuePosition = &w.Position
	}
	res.WaitReason = strOrNil(w.Reason)
	res.BlockedBy = strOrNil(w.BlockedBy)
}
