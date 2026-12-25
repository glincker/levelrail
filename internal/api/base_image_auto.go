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

	"github.com/glincker/levelrail/internal/baseimage"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/deploysafety"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	baseAutoInterval    = time.Minute
	baseAutoActor       = "system:base-image"
	baseAutoAuditAction = "base_image.auto_rebuild"
	baseAutoNote        = "automatic security rebuild: a base image was fixed"
)

// Why an opted-in app is not rebuilt now, besides the baseRebuild* reasons.
const (
	baseAutoChecksOff     = "checks_off"
	baseAutoScanOff       = "scan_off"
	baseAutoLimitOff      = "limit_off"
	baseAutoHourlyLimit   = "hourly_limit"
	baseAutoNotSecurity   = "not_security_fix"
	baseAutoStopped       = "stopped"
	baseAutoAppProtected  = "app_protected"
	baseAutoPublishLocked = "publish_locked"
	baseAutoRolledBefore  = "already_rolled_back"
	baseAutoNoRollback    = "no_rollback_target"
	baseAutoCooldown      = "cooldown"
	baseAutoWindow        = "outside_window"
	baseAutoFrozen        = "frozen"
	baseAutoNodeFull      = "node_full"
	baseAutoUnhealthy     = "unhealthy"
)

// How the last automatic rebuild ended.
const (
	baseRunBuildFailed     = "build_failed"
	baseRunRolloutFailed   = "rollout_failed"
	baseRunUnhealthy       = "unhealthy"
	baseRunOtherGuard      = "rolled_back_by_watch"
	baseRunCanceled        = "canceled"
	baseRunReplaced        = "replaced"
	baseRunHeld            = "held"
	baseRunChanged         = "app_changed"
	baseRunNotQueued       = "not_queued"
	baseRunUnchecked       = "unchecked"
	baseRunRollbackMissing = "rollback_unavailable"
)

var baseAutoMessages = map[string]string{
	baseAutoChecksOff:     "base image checks are off (setting base_images.check_hours)",
	baseAutoScanOff:       "turn on vulnerability scanning for this app, it is how a security fix is recognized",
	baseAutoLimitOff:      "automatic rebuilds are off for this instance (setting base_images.auto_rebuild_max_per_hour)",
	baseAutoHourlyLimit:   "the hourly limit of automatic rebuilds is reached",
	baseAutoNotSecurity:   "the newer base image is not confirmed to have fewer vulnerabilities",
	baseAutoStopped:       "the app is stopped or asleep",
	baseAutoAppProtected:  "the app is protected",
	baseAutoPublishLocked: "publishing is locked for this app",
	baseAutoRolledBefore:  "this fix was already tried and rolled back, rebuild by hand to try it again",
	baseAutoNoRollback:    "the running release has no pinned image to roll back to",
	baseAutoCooldown:      "the app was rebuilt automatically a short time ago",
	baseAutoWindow:        "waiting for the update window",
	baseAutoFrozen:        "waiting for the deploy freeze to end",
	baseAutoNodeFull:      "the node is out of room",
	baseAutoUnhealthy:     "the app is not healthy right now, so a rebuild could not be judged",
}

var baseRunMessages = map[string]string{
	baseRunBuildFailed:     "the build failed, the running release was not touched",
	baseRunRolloutFailed:   "the rebuilt release did not start",
	baseRunUnhealthy:       "the rebuilt release was not healthy",
	baseRunOtherGuard:      "the deploy watch rolled the rebuilt release back",
	baseRunCanceled:        "the rebuild was canceled",
	baseRunReplaced:        "another deploy took its place",
	baseRunHeld:            "the rebuild is held and waits for a person",
	baseRunChanged:         "the app was changed, stopped or removed before the health check ended",
	baseRunNotQueued:       "the rebuild could not be queued",
	baseRunUnchecked:       "the rebuilt release stayed live but its health could not be read",
	baseRunRollbackMissing: "the rebuilt release was not healthy and the previous image is gone, check the app by hand",
}

type baseAutoStore interface {
	GetBaseImageAutoRebuild(ctx context.Context, app string) (store.BaseImageAutoRebuild, error)
	ListBaseImageAutoRebuilds(ctx context.Context) ([]store.BaseImageAutoRebuild, error)
	SetBaseImageAutoRebuild(ctx context.Context, app string, enabled bool) error
	SaveBaseImageAutoRebuildRun(ctx context.Context, r store.BaseImageAutoRebuild) error
}

func (rt *Router) baseAutoStore() baseAutoStore {
	// ref: d3b8f9ae2356
	s, _ := rt.apps.(baseAutoStore)
	return s
}

// StartBaseImageAutoRebuild ticks until ctx is done. A tick does nothing while no app opted in.
func (rt *Router) StartBaseImageAutoRebuild(ctx context.Context) {
	footprint.Schedule(ctx, "base image auto rebuild", baseAutoInterval, rt.logger, func(ctx context.Context) error {
		return rt.baseAutoTick(ctx, time.Now())
	})
}

// baseAutoTick settles rebuilds in flight, also of apps that opted out meanwhile,
// then starts new ones up to the hourly limit. One app's error never stops the rest.
func (rt *Router) baseAutoTick(ctx context.Context, now time.Time) error {
	s := rt.baseAutoStore()
	if s == nil || rt.baseImages == nil || rt.runtimeSettings == nil {
		return nil
	}
	rows, err := s.ListBaseImageAutoRebuilds(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, row := range rows {
		if row.Status != store.BaseRebuildRunning {
			continue
		}
		if err := rt.baseAutoCheck(ctx, s, row, now); err != nil {
			errs = append(errs, fmt.Errorf("check automatic rebuild of %q: %w", row.AppName, err))
		}
	}
	left := rt.runtimeSettings.Int(ctx, runtimesettings.KeyBaseImageAutoMaxPerHour) - baseAutoRecent(rows, now)
	for _, row := range rows {
		if left <= 0 {
			break
		}
		if !row.Enabled || row.Status == store.BaseRebuildRunning {
			continue
		}
		plan, err := rt.baseAutoPlan(ctx, row, now)
		if errors.Is(err, store.ErrServiceNotFound) {
			continue
		}
		if err == nil && plan.blocked == "" {
			left--
			err = rt.baseAutoStart(ctx, s, row, plan, now)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("automatic rebuild of %q: %w", row.AppName, err))
		}
	}
	return errors.Join(errs...)
}

// baseAutoRecent counts rebuilds started in the last hour. One row per app is
// enough because the per app gap is never under an hour.
func baseAutoRecent(rows []store.BaseImageAutoRebuild, now time.Time) int {
	n := 0
	for _, r := range rows {
		if !r.StartedAt.IsZero() && now.Sub(r.StartedAt) < time.Hour {
			n++
		}
	}
	return n
}

type baseAutoPlan struct {
	state    baseImageState
	target   string
	rollback store.DeployAttempt
	// blocked is why nothing starts now, empty when a rebuild may start.
	blocked string
}

// baseAutoPlan applies every gate of a manual rebuild plus the ones only an
// unattended one needs. An unreadable gate is an error, never a pass.
func (rt *Router) baseAutoPlan(ctx context.Context, row store.BaseImageAutoRebuild, now time.Time) (baseAutoPlan, error) {
	var p baseAutoPlan
	block := func(code string) (baseAutoPlan, error) {
		p.blocked = code
		return p, nil
	}
	st, err := rt.baseImageState(ctx, row.AppName)
	if err != nil {
		return p, err
	}
	p.state = st
	name := st.svc.Name
	if rt.runtimeSettings.Int(ctx, runtimesettings.KeyBaseImageAutoMaxPerHour) <= 0 {
		return block(baseAutoLimitOff)
	}
	if !rt.baseImages.Enabled(ctx) {
		return block(baseAutoChecksOff)
	}
	if rt.supplyChain == nil || !rt.supplyChain.Config().Enabled {
		return block(baseAutoScanOff)
	}
	scan, err := rt.supplyChain.Settings(ctx, name)
	if err != nil {
		return p, fmt.Errorf("read scan settings: %w", err)
	}
	if !scan.Enabled {
		return block(baseAutoScanOff)
	}
	if st.svc.Suspended {
		return block(baseAutoStopped)
	}
	if st.reason != "" {
		return block(st.reason)
	}
	if !st.report.SecurityFix {
		return block(baseAutoNotSecurity)
	}
	p.target = baseFixTarget(st.report)
	if row.Status == store.BaseRebuildRolledBack && row.Target == p.target {
		return block(baseAutoRolledBefore)
	}
	if ps, ok := rt.apps.(appProtectionStore); ok {
		prot, err := ps.GetAppProtection(ctx, name)
		if err != nil {
			return p, fmt.Errorf("read app protection: %w", err)
		}
		if prot != nil {
			return block(baseAutoAppProtected)
		}
	}
	if locked, err := rt.publishLocked(ctx, name); err != nil {
		return p, err
	} else if locked {
		return block(baseAutoPublishLocked)
	}
	rollback, found, err := rt.baseAutoRollbackTarget(ctx, st.svc)
	if err != nil {
		return p, err
	}
	if !found {
		return block(baseAutoNoRollback)
	}
	p.rollback = rollback
	if now.Before(rt.baseAutoNextAllowed(ctx, row)) {
		return block(baseAutoCooldown)
	}
	if open, err := rt.baseAutoWindowOpen(ctx, name, now); err != nil {
		return p, err
	} else if !open {
		return block(baseAutoWindow)
	}
	frozen, _, err := rt.freezeCheck(ctx, name)
	if err != nil {
		return p, err
	}
	if frozen {
		return block(baseAutoFrozen)
	}
	if rt.nodeBlockReason(ctx, st.svc.NodeID) != "" {
		return block(baseAutoNodeFull)
	}
	bucket, err := rt.advisorAutoHealth(ctx, st.svc)
	if err != nil {
		return p, err
	}
	switch bucket {
	case appBucketRunning:
		return p, nil
	case appBucketAsleep, appBucketStopped:
		return block(baseAutoStopped)
	}
	return block(baseAutoUnhealthy)
}

// baseFixTarget identifies a set of moved base images.
func baseFixTarget(r baseimage.Report) string {
	var out []string
	for _, img := range r.Images {
		if img.Updated {
			out = append(out, img.Ref+"@"+img.LatestDigest)
		}
	}
	slices.Sort(out)
	return strings.Join(out, ",")
}

func (rt *Router) baseAutoNextAllowed(ctx context.Context, row store.BaseImageAutoRebuild) time.Time {
	if row.StartedAt.IsZero() {
		return time.Time{}
	}
	return row.StartedAt.Add(time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyBaseImageAutoGapHours)) * time.Hour)
}

func (rt *Router) baseAutoWindowOpen(ctx context.Context, name string, now time.Time) (bool, error) {
	u, err := rt.imageAutoUpdates.GetImageAutoUpdate(ctx, name)
	if err != nil {
		return false, fmt.Errorf("read update window: %w", err)
	}
	return inUpdateWindow(u.WindowCron, u.WindowMinutes, now), nil
}

func (rt *Router) publishLocked(ctx context.Context, name string) (bool, error) {
	locks := rt.deployPublishLocks()
	if locks == nil {
		return false, nil
	}
	lock, err := locks.GetPublishLock(ctx, name)
	if err != nil {
		return false, fmt.Errorf("read publish lock: %w", err)
	}
	return lock != nil, nil
}

// baseAutoRollbackTarget finds the pinned release that holds the running content.
// The rebuild reuses the commit's tag, so without a pin the old image is lost.
func (rt *Router) baseAutoRollbackTarget(ctx context.Context, svc store.DesiredService) (store.DeployAttempt, bool, error) {
	var none store.DeployAttempt
	id := svc.LocalImageID()
	if rt.deployGate == nil || id == "" {
		return none, false, nil
	}
	pins, err := rt.deployGate.ListRollbackPins(ctx, svc.Name)
	if err != nil {
		return none, false, fmt.Errorf("list rollback pins: %w", err)
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, svc.Name)
	if err != nil {
		return none, false, fmt.Errorf("list deploys: %w", err)
	}
	for _, pin := range pins {
		if pin.Image != svc.Image || pin.ImageID != id || pin.PinRef == "" {
			continue
		}
		i := slices.IndexFunc(attempts, func(a store.DeployAttempt) bool { return a.ID == pin.DeployAttemptID })
		if i < 0 {
			continue
		}
		if _, status, _ := rt.rollbackImageRef(ctx, attempts[i], &pin); status == 0 {
			return attempts[i], true, nil
		}
	}
	return none, false, nil
}

// baseAutoStart records the run before queueing, so a restart in between is still settled.
func (rt *Router) baseAutoStart(ctx context.Context, s baseAutoStore, row store.BaseImageAutoRebuild, p baseAutoPlan, now time.Time) error {
	run := store.BaseImageAutoRebuild{
		AppName: row.AppName, Status: store.BaseRebuildRunning, Target: p.target, RollbackAttemptID: p.rollback.ID, StartedAt: now,
	}
	if err := s.SaveBaseImageAutoRebuildRun(ctx, run); err != nil {
		return err
	}
	id, err := rt.queueBaseRebuild(ctx, p.state, deploy.HeldRequest{BulkRebuild: true, AutoRebuild: true})
	if errors.Is(err, errBaseRebuildRaced) {
		return rt.baseAutoEnd(ctx, s, run, store.BaseRebuildSuperseded, baseRunReplaced, now)
	}
	if err != nil {
		return errors.Join(err, rt.baseAutoEnd(ctx, s, run, store.BaseRebuildFailed, baseRunNotQueued, now))
	}
	run.AttemptID = id
	if err := s.SaveBaseImageAutoRebuildRun(ctx, run); err != nil {
		return err
	}
	if err := rt.deploySafety.SetDeployAttemptReason(ctx, id, baseAutoNote); err != nil {
		rt.logger.Warn("base image auto rebuild: record reason failed", slog.String("attempt_id", id), slog.String("error", err.Error()))
	}
	rt.baseAutoAudit(ctx, run)
	return nil
}

// autoRebuildStartRefusal rechecks what may have changed while the rebuild waited in the queue.
func (rt *Router) autoRebuildStartRefusal(ctx context.Context, name string, now time.Time) (string, error) {
	s := rt.baseAutoStore()
	if s == nil || rt.runtimeSettings == nil {
		return "automatic rebuilds are not available", nil
	}
	if rt.runtimeSettings.Int(ctx, runtimesettings.KeyBaseImageAutoMaxPerHour) <= 0 {
		return baseAutoMessages[baseAutoLimitOff], nil
	}
	row, err := s.GetBaseImageAutoRebuild(ctx, name)
	if err != nil {
		return "", err
	}
	if !row.Enabled {
		return "automatic rebuilds were turned off", nil
	}
	if open, err := rt.baseAutoWindowOpen(ctx, name, now); err != nil {
		return "", err
	} else if !open {
		return "the update window closed", nil
	}
	if locked, err := rt.publishLocked(ctx, name); err != nil {
		return "", err
	} else if locked {
		return "publish lock", nil
	}
	return "", nil
}

func (rt *Router) baseAutoEnd(ctx context.Context, s baseAutoStore, run store.BaseImageAutoRebuild, status, reason string, now time.Time) error {
	run.Status, run.Reason, run.FinishedAt = status, reason, now
	if err := s.SaveBaseImageAutoRebuildRun(ctx, run); err != nil {
		return err
	}
	rt.baseAutoAudit(ctx, run)
	return nil
}

// baseAutoAttempt finds the run's deploy and any newer one that changed the app.
// Attempts are newest first; a build that never went live did not change anything.
func baseAutoAttempt(run store.BaseImageAutoRebuild, attempts []store.DeployAttempt) (mine, newer *store.DeployAttempt) {
	for i := range attempts {
		a := &attempts[i]
		hr, _ := queuedRequest(*a)
		lost := run.AttemptID == "" && hr.AutoRebuild && !a.StartedAt.Before(run.StartedAt.Truncate(time.Second))
		if a.ID == run.AttemptID || lost {
			return a, newer
		}
		live := a.Status == store.DeployAttemptStatusSucceeded || a.Status == store.DeployAttemptStatusRunning ||
			a.Status == store.DeployAttemptStatusQueued || a.RolloutState != ""
		if newer == nil && live {
			newer = a
		}
	}
	return nil, nil
}

// baseAutoCheck follows one rebuild to its end: kept, rolled back or handed over to a newer change.
func (rt *Router) baseAutoCheck(ctx context.Context, s baseAutoStore, run store.BaseImageAutoRebuild, now time.Time) error {
	end := func(status, reason string) error { return rt.baseAutoEnd(ctx, s, run, status, reason, now) }
	svc, err := rt.apps.GetDesiredService(ctx, run.AppName)
	if errors.Is(err, store.ErrServiceNotFound) {
		return end(store.BaseRebuildSuperseded, baseRunChanged)
	}
	if err != nil {
		return err
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, svc.Name)
	if err != nil {
		return fmt.Errorf("list deploys: %w", err)
	}
	a, newer := baseAutoAttempt(run, attempts)
	if a == nil {
		return end(store.BaseRebuildFailed, baseRunNotQueued)
	}
	run.AttemptID = a.ID
	switch a.Status {
	case store.DeployAttemptStatusQueued, store.DeployAttemptStatusRunning, store.DeployAttemptStatusPending:
		return nil
	case store.DeployAttemptStatusCanceled:
		return end(store.BaseRebuildSuperseded, baseRunCanceled)
	case store.DeployAttemptStatusSuperseded:
		return end(store.BaseRebuildSuperseded, baseRunReplaced)
	case store.DeployAttemptStatusHeld, store.DeployAttemptStatusAwaitingApproval:
		return end(store.BaseRebuildSuperseded, baseRunHeld)
	}
	if newer != nil {
		if newer.Source == store.DeployAttemptSourceAutoRollback {
			return end(store.BaseRebuildRolledBack, baseRunOtherGuard)
		}
		return end(store.BaseRebuildSuperseded, baseRunReplaced)
	}
	if a.Status != store.DeployAttemptStatusSucceeded && a.RolloutState == "" {
		return end(store.BaseRebuildFailed, baseRunBuildFailed)
	}
	if svc.Image != a.Image || svc.Suspended {
		return end(store.BaseRebuildSuperseded, baseRunChanged)
	}
	// An unreachable runtime says nothing about the release, so it only delays the verdict.
	unreadable := strings.HasPrefix(a.Error, store.InspectFailureReasonPrefix)
	if a.Status != store.DeployAttemptStatusSucceeded && !unreadable {
		return rt.baseAutoRollback(ctx, s, run, *svc, attempts, baseRunRolloutFailed, now)
	}
	verify := time.Duration(rt.runtimeSettings.Int(ctx, runtimesettings.KeyBaseImageAutoCheckMinutes)) * time.Minute
	if run.VerifyUntil.IsZero() {
		run.VerifyUntil = now.Add(verify)
		if err := s.SaveBaseImageAutoRebuildRun(ctx, run); err != nil {
			return err
		}
	}
	bucket, err := rt.advisorAutoHealth(ctx, *svc)
	if err != nil || unreadable {
		if now.Before(run.VerifyUntil.Add(verify)) {
			return err
		}
		return end(store.BaseRebuildInconclusive, baseRunUnchecked)
	}
	serving, due := a.RolloutState == store.RolloutStateServing, !now.Before(run.VerifyUntil)
	switch {
	case serving && bucket == appBucketFailing:
	case !due:
		return nil
	case bucket == appBucketAsleep:
		return end(store.BaseRebuildInconclusive, baseRunUnchecked)
	case serving && bucket == appBucketRunning:
		return end(store.BaseRebuildApplied, "")
	}
	return rt.baseAutoRollback(ctx, s, run, *svc, attempts, baseRunUnhealthy, now)
}

// baseRollbackStore refuses to save a rollback over a release that changed after the verdict.
type baseRollbackStore struct {
	deployTriggerImageStore
	image, imageID string
}

func (s baseRollbackStore) GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error) {
	fresh, err := s.deployTriggerImageStore.GetDesiredService(ctx, name)
	if err != nil {
		return nil, err
	}
	if fresh.Image != s.image || fresh.ImageID != s.imageID {
		return nil, deploy.ErrNewerRelease
	}
	// The pin exists only on this node, so an always-pull policy would fail.
	fresh.PullPolicy = ""
	return fresh, nil
}

// baseAutoRollback puts the pinned release back. Like every automatic rollback it
// ignores freezes and windows, but an emergency lock holds it until the lock lifts.
func (rt *Router) baseAutoRollback(ctx context.Context, s baseAutoStore, run store.BaseImageAutoRebuild, svc store.DesiredService, attempts []store.DeployAttempt, why string, now time.Time) error {
	if rt.emergencyLockedNow(ctx) {
		return nil
	}
	i := slices.IndexFunc(attempts, func(a store.DeployAttempt) bool { return a.ID == run.RollbackAttemptID })
	if i < 0 {
		return rt.baseAutoEnd(ctx, s, run, store.BaseRebuildFailed, baseRunRollbackMissing, now)
	}
	target := attempts[i]
	pin := rt.rollbackPin(ctx, target)
	ref, status, msg := rt.rollbackImageRef(ctx, target, pin)
	if status == http.StatusBadGateway {
		return errors.New(msg)
	}
	if status != 0 || !deploy.LocalOnlyRef(pin, ref) {
		return rt.baseAutoEnd(ctx, s, run, store.BaseRebuildFailed, baseRunRollbackMissing, now)
	}
	// Held through the save, as a rollback by a person does.
	unlock := lockAppName(svc.Name)
	defer unlock()
	// Held through the deploy, so no newer deploy starts in between; the next tick judges again.
	rt.buildStartMu.Lock()
	defer rt.buildStartMu.Unlock()
	if rt.deployUnderWay(ctx, svc.Name) {
		return nil
	}
	guarded := baseRollbackStore{deployTriggerImageStore{rt}, svc.Image, svc.ImageID}
	restored, err := guarded.GetDesiredService(ctx, svc.Name)
	if errors.Is(err, deploy.ErrNewerRelease) || errors.Is(err, store.ErrServiceNotFound) {
		return rt.baseAutoEnd(ctx, s, run, store.BaseRebuildSuperseded, baseRunChanged, now)
	}
	if err != nil {
		return err
	}
	deploy.MarkRollback(restored, target)
	trigger := rt.imageTrigger(ctx, *restored, false, deploysafety.ReasonAutoRolledBack)
	trigger.Store, trigger.Resolver = guarded, nil
	trigger.Source, trigger.Rollback = store.DeployAttemptSourceAutoRollback, true
	if _, err := trigger.Deploy(ctx, *restored, ref); errors.Is(err, deploy.ErrNewerRelease) {
		return rt.baseAutoEnd(ctx, s, run, store.BaseRebuildSuperseded, baseRunReplaced, now)
	} else if err != nil {
		return fmt.Errorf("roll back to deploy %s: %w", target.ID, err)
	}
	// A failed mark keeps later rollbacks from choosing the bad rebuild.
	if fs, ok := rt.deployAttempts.(interface {
		FailDeployAttemptWithReason(ctx context.Context, id, reason, message string) (bool, error)
	}); ok {
		if _, err := fs.FailDeployAttemptWithReason(ctx, run.AttemptID, deploysafety.ReasonAutoRolledBack, baseRunMessages[why]); err != nil {
			rt.logger.Warn("base image auto rebuild: mark attempt failed", slog.String("attempt_id", run.AttemptID), slog.String("error", err.Error()))
		}
	}
	return rt.baseAutoEnd(ctx, s, run, store.BaseRebuildRolledBack, why, now)
}

// baseAutoAudit writes the audit row and log line of a run; failures are logged, the change already happened.
func (rt *Router) baseAutoAudit(ctx context.Context, run store.BaseImageAutoRebuild) {
	rt.logger.Info("base image auto rebuild", slog.String("name", run.AppName), slog.String("status", run.Status),
		slog.String("reason", run.Reason), slog.String("attempt_id", run.AttemptID))
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err == nil {
		detail, _ := json.Marshal(map[string]string{
			"status": run.Status, "reason": run.Reason, "deploy_id": run.AttemptID, "rollback_deploy_id": run.RollbackAttemptID, "base_images": run.Target,
		})
		err = rt.auditLog.SaveAuditEntry(ctx, store.AuditEntry{
			ID: id, ActorType: "system", ActorID: baseAutoActor, ActorName: "base image rebuild", Ability: AbilityDeploy,
			Method: auditMethodEvent, Path: "/api/v1/apps/" + run.AppName + "/base-image/auto-rebuild", StatusCode: http.StatusOK,
			Action: baseAutoAuditAction, Detail: string(detail), ClientKind: "system", CreatedAt: store.FormatAuditTime(time.Now()),
		})
	}
	if err != nil {
		rt.logger.Error("base image auto rebuild: save audit entry", slog.String("name", run.AppName), slog.String("error", err.Error()))
	}
}

type baseAutoRun struct {
	Status string `json:"status"`
	// Reason is a stable code, Message the same in plain English.
	Reason           string     `json:"reason,omitempty"`
	Message          string     `json:"message,omitempty"`
	DeployID         string     `json:"deploy_id,omitempty"`
	RollbackDeployID string     `json:"rollback_deploy_id,omitempty"`
	StartedAt        time.Time  `json:"started_at"`
	VerifyUntil      *time.Time `json:"verify_until,omitempty"`
	FinishedAt       *time.Time `json:"finished_at,omitempty"`
}

type baseAutoResource struct {
	Enabled bool `json:"enabled"`
	// WindowCron and WindowMinutes are the app's update window (UTC), shared with image auto-update. Empty means any time.
	WindowCron    string `json:"window_cron,omitempty"`
	WindowMinutes int    `json:"window_minutes,omitempty"`
	// Blocked is the code of what a rebuild waits for now, empty when nothing does.
	Blocked        string       `json:"blocked,omitempty"`
	BlockedMessage string       `json:"blocked_message,omitempty"`
	NextAllowedAt  *time.Time   `json:"next_allowed_at,omitempty"`
	HealthMinutes  int          `json:"health_minutes"`
	LastRun        *baseAutoRun `json:"last_run,omitempty"`
}

type setBaseAutoRequest struct {
	Enabled *bool `json:"enabled,omitempty"`
	// Window fields are left untouched when omitted; an empty cron clears the window.
	WindowCron    *string `json:"window_cron,omitempty"`
	WindowMinutes *int    `json:"window_minutes,omitempty"`
}

// baseAutoReady writes the error response itself when it returns nil.
func (rt *Router) baseAutoReady(w http.ResponseWriter, r *http.Request) baseAutoStore {
	s := rt.baseAutoStore()
	if s == nil || rt.baseImages == nil || rt.runtimeSettings == nil {
		writeError(w, http.StatusNotImplemented, "base image checks are not configured on this control plane")
		return nil
	}
	name := r.PathValue("name")
	if _, err := rt.apps.GetDesiredService(r.Context(), name); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return nil
	} else if err != nil {
		rt.internalError(w, "api: base image auto rebuild: load app", err, slog.String("name", name))
		return nil
	}
	return s
}

func (rt *Router) writeBaseAuto(w http.ResponseWriter, r *http.Request, s baseAutoStore) {
	ctx, name, now := r.Context(), r.PathValue("name"), time.Now()
	fail := func(err error) {
		rt.internalError(w, "api: base image auto rebuild", err, slog.String("name", name))
	}
	row, err := s.GetBaseImageAutoRebuild(ctx, name)
	if err != nil {
		fail(err)
		return
	}
	u, err := rt.imageAutoUpdates.GetImageAutoUpdate(ctx, name)
	if err != nil {
		fail(err)
		return
	}
	out := baseAutoResource{
		Enabled: row.Enabled, WindowCron: u.WindowCron, WindowMinutes: u.WindowMinutes,
		HealthMinutes: rt.runtimeSettings.Int(ctx, runtimesettings.KeyBaseImageAutoCheckMinutes),
	}
	if row.Status != store.BaseRebuildRunning {
		plan, err := rt.baseAutoPlan(ctx, row, now)
		if err != nil {
			fail(err)
			return
		}
		out.Blocked = plan.blocked
		if out.Blocked == "" && row.Enabled {
			rows, err := s.ListBaseImageAutoRebuilds(ctx)
			if err != nil {
				fail(err)
				return
			}
			if baseAutoRecent(rows, now) >= rt.runtimeSettings.Int(ctx, runtimesettings.KeyBaseImageAutoMaxPerHour) {
				out.Blocked = baseAutoHourlyLimit
			}
		}
		out.BlockedMessage = baseAutoMessages[out.Blocked]
		if out.BlockedMessage == "" {
			out.BlockedMessage = baseRebuildMessages[out.Blocked]
		}
		if out.Blocked == baseAutoCooldown {
			next := rt.baseAutoNextAllowed(ctx, row)
			out.NextAllowedAt = &next
		}
	}
	if row.Status != "" {
		out.LastRun = &baseAutoRun{
			Status: row.Status, Reason: row.Reason, Message: baseRunMessages[row.Reason], DeployID: row.AttemptID, StartedAt: row.StartedAt,
		}
		if row.Status == store.BaseRebuildRolledBack {
			out.LastRun.RollbackDeployID = row.RollbackAttemptID
		}
		if !row.VerifyUntil.IsZero() {
			out.LastRun.VerifyUntil = &row.VerifyUntil
		}
		if !row.FinishedAt.IsZero() {
			out.LastRun.FinishedAt = &row.FinishedAt
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetBaseImageAutoRebuild handles GET /api/v1/apps/{name}/base-image/auto-rebuild.
func (rt *Router) handleGetBaseImageAutoRebuild(w http.ResponseWriter, r *http.Request) {
	if s := rt.baseAutoReady(w, r); s != nil {
		rt.writeBaseAuto(w, r, s)
	}
}

// handleSetBaseImageAutoRebuild handles PUT /api/v1/apps/{name}/base-image/auto-rebuild.
func (rt *Router) handleSetBaseImageAutoRebuild(w http.ResponseWriter, r *http.Request) {
	s := rt.baseAutoReady(w, r)
	if s == nil {
		return
	}
	var req setBaseAutoRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Enabled == nil && req.WindowCron == nil {
		writeError(w, http.StatusBadRequest, "send enabled, window_cron or both")
		return
	}
	cron, minutes, err := resolveUpdateWindow(setImageAutoUpdateRequest{WindowCron: req.WindowCron, WindowMinutes: req.WindowMinutes})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name := r.PathValue("name")
	// The window is saved first, so turning this on never leaves a moment without it.
	if req.WindowCron != nil {
		if err := rt.imageAutoUpdates.SetImageAutoUpdateWindow(r.Context(), name, cron, minutes); err != nil {
			rt.internalError(w, "api: base image auto rebuild: save window", err, slog.String("name", name))
			return
		}
	}
	if req.Enabled != nil {
		if err := s.SetBaseImageAutoRebuild(r.Context(), name, *req.Enabled); err != nil {
			rt.internalError(w, "api: base image auto rebuild: save", err, slog.String("name", name))
			return
		}
	}
	rt.writeBaseAuto(w, r, s)
}
