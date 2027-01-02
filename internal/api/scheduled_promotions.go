package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/scheduledeploy"
	"github.com/glincker/levelrail/internal/store"
)

const (
	scheduledPromoteActorName   = "scheduled-promotion"
	scheduledPromoteAuditAction = "app.promote.scheduled"

	// The route a scheduled promotion was accepted on; the agent gates are replayed against it.
	promoteRoutePattern = "POST /api/v1/apps/{name}/promote"

	msgScheduledPromoteAccess = "this credential cannot run a promotion later: it needs deploy access to both apps when the promotion runs"
	msgScheduledPromoteImage  = "the source app no longer runs the scheduled image, so the required healthy time cannot be measured for it; schedule the promotion again"
	msgScheduledPromoteMoved  = "the source app, the target app or the environment changed since this promotion was scheduled"
)

// promotionSchedule is who asked for a promotion to run later, and when.
type promotionSchedule struct {
	runAt                         time.Time
	actorType, actorID, actorName string
}

// promotionRefusal is why a promotion may not run at a given time; the zero value lets it pass.
type promotionRefusal struct {
	status int
	reason string
}

// promotionScheduleFor reads run_at. nil with ok true means promote now; ok false means a response was written.
func (rt *Router) promotionScheduleFor(w http.ResponseWriter, r *http.Request, raw string, overrides bool) (*promotionSchedule, bool) {
	// ref: 49c3b8f32b8c
	if strings.TrimSpace(raw) == "" {
		return nil, true
	}
	// An override is a decision about the state right now, so it cannot be stored for later.
	if overrides {
		writeError(w, http.StatusBadRequest, "force, override_soak and override_freeze only work for a promotion that runs now; remove them or run_at")
		return nil, false
	}
	at, err := parseAppScheduleRunAt(raw, time.Now())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return nil, false
	}
	s := &promotionSchedule{runAt: at}
	var ok bool
	if s.actorType, s.actorID, s.actorName, ok = rt.currentActor(r); !ok {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return nil, false
	}
	return s, true
}

// schedulePromotion answers a single promote that named a run_at. The caller already checked the
// source, the target rights, the signature and the confirmation.
func (rt *Router) schedulePromotion(w http.ResponseWriter, r *http.Request, s promotionSchedule, res promoteResolution, rel *store.Release, includeEnv bool) {
	image, releaseID := rt.promotionHoldImage(r.Context(), res.source, rel)
	refusal, err := rt.scheduledPromotionRefusal(r.Context(), s, res, image, s.runAt)
	if err != nil {
		rt.internalError(w, "api: schedule promotion: check failed", err, slog.String("source", res.source.Name))
		return
	}
	if refusal.reason != "" {
		writeError(w, refusal.status, refusal.reason)
		return
	}
	gateTarget := envContractTarget(&res.target)
	if includeEnv {
		applyPromoteEnv(gateTarget, res.source, buildPromoteDiff(res.source, res.target))
	}
	// Nothing deploys yet, so the warn event is left to the run.
	if _, ok := rt.envContractDeployGuard(w, r, gateTarget, false); !ok {
		return
	}
	created, err := rt.saveScheduledPromotion(r, s, res, image, releaseID, includeEnv, "")
	if err != nil {
		rt.internalError(w, "api: schedule promotion failed", err, slog.String("source", res.source.Name))
		return
	}
	out := toScheduledDeployResource(created)
	writeJSON(w, http.StatusAccepted, deployTriggerResult{Scheduled: &out})
}

// scheduleBulkPromotion schedules one pair of an environment promote and records the outcome in row.
func (rt *Router) scheduleBulkPromotion(r *http.Request, s promotionSchedule, res promoteResolution, includeEnv bool, batchID string, row *environmentPromoteApp) {
	ctx := r.Context()
	fail := func(err error) {
		rt.logger.Warn("api: bulk promote: schedule failed", slog.String("source", res.source.Name), slog.String("target", res.target.Name), slog.String("error", err.Error()))
		row.Status, row.Reason = bulkPromoteFailed, "could not schedule this promotion"
	}
	denied, err := rt.firstDeniedRef(r, AbilityDeploy, []resourceRef{appRef(res.target.Name)})
	if err != nil {
		fail(err)
		return
	}
	if denied != nil {
		row.Status, row.Reason = bulkPromoteBlocked, "your account lacks deploy rights on "+res.target.Name
		return
	}
	image := rt.promotionPinnedImage(ctx, res.source)
	refusal, err := rt.scheduledPromotionRefusal(ctx, s, res, image, s.runAt)
	if err != nil {
		fail(err)
		return
	}
	if refusal.reason != "" {
		row.Status, row.Reason = bulkPromoteBlocked, refusal.reason
		return
	}
	if reason, _ := rt.bulkContractGate(r, res.source, res.target, includeEnv); reason != "" {
		row.Status, row.Reason = bulkPromoteBlocked, reason
		return
	}
	created, err := rt.saveScheduledPromotion(r, s, res, image, "", includeEnv, batchID)
	if err != nil {
		fail(err)
		return
	}
	row.Status, row.ScheduledDeployID = bulkPromoteScheduled, created.ID
}

func (rt *Router) saveScheduledPromotion(r *http.Request, s promotionSchedule, res promoteResolution, image, releaseID string, includeEnv bool, batchID string) (store.ScheduledDeploy, error) {
	snapshot, err := rt.promoteEnvSnapshot(r.Context(), res.source, res.target, includeEnv)
	if err != nil {
		return store.ScheduledDeploy{}, err
	}
	created, err := rt.scheduledDeploys.CreateScheduledDeploy(r.Context(), store.ScheduledDeploy{
		ServiceName: res.target.Name, Kind: store.ScheduledDeployKindPromote, Image: image, RunAt: s.runAt,
		CreatedByType: s.actorType, CreatedBy: s.actorID, CreatedByName: s.actorName,
		SourceApp: res.source.Name, EnvironmentID: res.env.ID, ReleaseID: releaseID,
		IncludeEnv: includeEnv, PromoteEnv: snapshot, BatchID: batchID,
	})
	if err != nil {
		return store.ScheduledDeploy{}, err
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: res.target.Name, Kind: appEventScheduledDeploy,
		Title: "Promotion scheduled for " + created.RunAt.Format(time.RFC3339), Detail: scheduledDeployTarget(created)})
	return created, nil
}

// scheduledPromotionRefusal is the shared gate: it runs when the promotion is scheduled, for the
// planned time, and again when it is due. Reasons never name the source app, target readers see them.
func (rt *Router) scheduledPromotionRefusal(ctx context.Context, s promotionSchedule, res promoteResolution, image string, at time.Time) (promotionRefusal, error) {
	target := res.target
	if target.EnvironmentID != "" && target.EnvironmentID != res.env.ID {
		return promotionRefusal{http.StatusConflict, "the target app is in a different environment than the one picked"}, nil
	}
	allowed, err := rt.principalMayPromote(ctx, store.AppAutoPromote{
		AppName: res.source.Name, TargetApp: target.Name, EnabledByType: s.actorType, EnabledByID: s.actorID,
	}, res.env.ID, true)
	if err != nil {
		return promotionRefusal{}, err
	}
	if !allowed {
		return promotionRefusal{http.StatusForbidden, msgScheduledPromoteAccess}, nil
	}
	if msg, err := rt.bindMountRequesterRefusal(ctx, target.BindMounts, res.source.Name, s.actorType, s.actorID); err != nil {
		return promotionRefusal{}, err
	} else if msg != "" {
		return promotionRefusal{http.StatusForbidden, msg}, nil
	}
	if msg := rt.appProtectedReason(ctx, target.Name); msg != "" {
		return promotionRefusal{http.StatusLocked, msg}, nil
	}
	if rt.publishLocks != nil {
		lock, err := rt.publishLocks.GetPublishLock(ctx, target.Name)
		if err != nil {
			return promotionRefusal{}, fmt.Errorf("check publish lock: %w", err)
		}
		if lock != nil {
			return promotionRefusal{http.StatusConflict, "publishing to the target app is locked: " + lock.Reason}, nil
		}
	}
	frozen, reason, err := rt.freezeCheckAt(ctx, target.Name, at)
	if err != nil {
		return promotionRefusal{}, err
	}
	if frozen {
		return promotionRefusal{http.StatusLocked, "deploy freeze at " + at.UTC().Format(time.RFC3339) + ": " + reason}, nil
	}
	blockers, err := rt.promoteBlockers(ctx, res.source)
	if err != nil {
		return promotionRefusal{}, err
	}
	blockers = append(blockers, rt.promoteVulnBlockers(ctx, res.source.Name, image, res.env.Protected)...)
	if len(blockers) > 0 {
		return promotionRefusal{http.StatusConflict, strings.Join(blockers, "; ")}, nil
	}
	candidate := target
	candidate.Image = image
	msg, err := rt.deployPolicyRefusal(ctx, candidate)
	if err != nil {
		return promotionRefusal{}, err
	}
	if msg != "" {
		return promotionRefusal{http.StatusConflict, msg}, nil
	}
	if status, msg := rt.enforceImageSignatureFor(ctx, target.Name, image); status != 0 {
		return promotionRefusal{status, msg}, nil
	}
	return promotionRefusal{}, nil
}

// executeScheduledPromotion promotes the pinned image of a due row as its requester. Every refusal
// ends the row as failed: nothing retries a promotion the requester did not see fail.
func (rt *Router) executeScheduledPromotion(ctx context.Context, d store.ScheduledDeploy, target store.DesiredService) (scheduledeploy.Outcome, error) {
	var none scheduledeploy.Outcome
	res, err := rt.scheduledPromotionTarget(ctx, d, target)
	if err != nil {
		return none, err
	}
	now := time.Now()
	who := promotionSchedule{runAt: d.RunAt, actorType: d.CreatedByType, actorID: d.CreatedBy, actorName: d.CreatedByName}
	refusal, err := rt.scheduledPromotionRefusal(ctx, who, res, d.Image, now)
	if err != nil {
		return none, err
	}
	if refusal.reason != "" {
		return none, errors.New(refusal.reason)
	}
	soak, err := rt.promoteSoak(ctx, res.source.Name)
	if err != nil {
		return none, fmt.Errorf("check healthy time: %w", err)
	}
	// Healthy time is measured on what the source runs now, so it only counts for that image.
	if soak != nil && !rt.sourceRunsScheduledImage(ctx, res.source, d) {
		return none, errors.New(msgScheduledPromoteImage)
	}
	if soak != nil && soak.RemainingSeconds > 0 {
		return none, fmt.Errorf("the source app has not been healthy for the required time, %s left", time.Duration(soak.RemainingSeconds)*time.Second)
	}
	if why, err := rt.conditionalPromotionRefusal(ctx, d); err != nil {
		return none, err
	} else if why != "" {
		return none, errors.New("condition failed: " + why)
	}
	next := target
	added, sensitive, err := applyPromoteEnvSnapshot(&next, d.PromoteEnv)
	if err != nil {
		return none, err
	}
	if promoteImageRef(target) == d.Image && maps.Equal(next.Env, target.Env) {
		return scheduledeploy.Outcome{Message: "already running " + d.Image}, nil
	}
	contract, contractDone := rt.envContractDeployRefusal(ctx, &next, appEventActorSystem)
	if contract != "" {
		return none, errors.New(contract)
	}
	// Last gate, so a promotion refused above does not use up the agent's day.
	if msg, err := rt.chargeScheduledPromotion(ctx, d, now); err != nil {
		return none, err
	} else if msg != "" {
		return none, errors.New(msg)
	}

	if rt.deployNeedsApproval(ctx, res.env) {
		a, err := rt.fileDeployApproval(ctx, d.CreatedByType, d.CreatedBy, d.CreatedByName, res.env, target.Name, res.source.Name,
			store.DeployApprovalActionPromote, d.Image,
			deployApprovalOptions{includeEnv: d.IncludeEnv, promoteEnv: d.PromoteEnv, releaseID: d.ReleaseID, batchID: d.BatchID})
		return scheduledeploy.Outcome{ApprovalID: a.ID}, err
	}

	var rel *store.Release
	if d.ReleaseID != "" {
		rel = &store.Release{ID: d.ReleaseID, ImageRef: d.Image}
	}
	if err := rt.protectPromotedEnv(ctx, res.source.Name, next.Name, added, sensitive); err != nil {
		return none, err
	}
	res.target = next
	// The env diff is already on the target, so applyPromotion must not compute a new one.
	updated, err := rt.applyPromotion(ctx, res, rel, d.Image, false, d.CreatedByName)
	if err != nil {
		if errors.Is(err, errPromoteImageGone) {
			return none, errors.New("the image is no longer in its registry")
		}
		if errors.Is(err, store.ErrDesiredImageRefused) {
			return none, errors.New(imageRefusedMessage)
		}
		return none, err
	}
	if st := rt.promotions(); st != nil {
		rt.savePromotion(ctx, st, store.EnvironmentPromotion{
			ProjectID: res.env.ProjectID, FromEnvironmentID: res.source.EnvironmentID, ToEnvironmentID: res.env.ID,
			ActorType: d.CreatedByType, ActorID: d.CreatedBy, ActorName: d.CreatedByName,
			Apps: []store.PromotionApp{promotionApp(res.source, target, updated, promotionResultPromoted)},
		})
	}
	rt.auditSystemEvent(ctx, scheduledPromoteActorName, scheduledPromoteAuditAction,
		fmt.Sprintf("%s to %s as %s (%s, scheduled by %s)", res.source.Name, target.Name, d.Image, d.ID, d.CreatedByName))
	rt.nudgeReconciler()
	contractDone()
	return scheduledeploy.Outcome{Message: "promoted " + d.Image}, nil
}

// scheduledPromotionTarget reloads both sides and refuses when either left the project or environment it was scheduled for.
func (rt *Router) scheduledPromotionTarget(ctx context.Context, d store.ScheduledDeploy, target store.DesiredService) (promoteResolution, error) {
	var none promoteResolution
	source, err := rt.apps.GetDesiredService(ctx, d.SourceApp)
	if errors.Is(err, store.ErrServiceNotFound) {
		return none, errors.New("the source app no longer exists")
	}
	if err != nil {
		return none, fmt.Errorf("load source app: %w", err)
	}
	env, err := rt.environments.GetEnvironment(ctx, d.EnvironmentID)
	if errors.Is(err, store.ErrEnvironmentNotFound) {
		return none, errors.New(msgScheduledPromoteMoved)
	}
	if err != nil {
		return none, fmt.Errorf("load environment: %w", err)
	}
	for _, svc := range []store.DesiredService{*source, target} {
		project, err := rt.appProject(ctx, svc)
		if err != nil {
			return none, err
		}
		if project == "" || project != env.ProjectID {
			return none, errors.New(msgScheduledPromoteMoved)
		}
	}
	return promoteResolution{source: *source, target: target, env: env}, nil
}

// sourceRunsScheduledImage compares by release, then digest. A tag without a digest is only
// compared by name when no release was stored to tell two builds of it apart.
func (rt *Router) sourceRunsScheduledImage(ctx context.Context, source store.DesiredService, d store.ScheduledDeploy) bool {
	image, releaseID := rt.promotionHoldImage(ctx, source, rt.promotionRelease(ctx, source))
	if d.ReleaseID != "" && d.ReleaseID == releaseID {
		return true
	}
	if digest := docker.ImageDigestOf(d.Image); digest != "" {
		return docker.ImageDigestOf(image) == digest
	}
	return d.ReleaseID == "" && docker.UnpinImageRef(image) == d.Image
}

type agentRouteKey struct{}

// withAgentRoute names the app route agentMayPromote replays instead of the promote route.
func withAgentRoute(ctx context.Context, pattern string) context.Context {
	return context.WithValue(ctx, agentRouteKey{}, pattern)
}

// agentMayPromote replays the live agent gates of the promote route, or the one set by withAgentRoute, for a stored agent token:
// the linked agent and its owner, the AI control mode, the writable projects and production reach.
// A delete must pass the deploy gate as well as its own, so it is never easier than a deploy.
func (rt *Router) agentMayPromote(ctx context.Context, rec *store.APIToken, source string) (bool, error) {
	if err := rt.bindAgent(ctx, rec); err != nil {
		return false, err
	}
	if rec.AgentName == "" || rt.aiControl == nil {
		return true, nil
	}
	pattern, ok := ctx.Value(agentRouteKey{}).(string)
	if !ok {
		pattern = promoteRoutePattern
	}
	kind := "app"
	if pattern == restoreRoutePattern {
		// A deleted app has no environment to look up; the live request names no resource either.
		kind = ""
	}
	allowed := func(ability, method, pattern string) (bool, error) {
		reason, err := rt.agentAccessRefusal(ctx, rec, agentRequest{
			Ability: ability, Method: method, Path: strings.Replace(routePath(pattern), "{name}", source, 1),
			Pattern: pattern, ResourceKind: kind, ResourceName: source,
		})
		return err == nil && reason == "", err
	}
	if pattern == deleteRoutePattern {
		if ok, err := allowed(AbilityWrite, http.MethodDelete, pattern); err != nil || !ok {
			return false, err
		}
		pattern = deployRoutePattern
	}
	return allowed(AbilityDeploy, http.MethodPost, pattern)
}

// chargeScheduledPromotion counts a promotion against the agent's cap of the day it runs. The request
// itself was counted on the day it was made, so a same day run is not charged twice.
func (rt *Router) chargeScheduledPromotion(ctx context.Context, d store.ScheduledDeploy, now time.Time) (string, error) {
	budgets, ok := rt.agentBudgets()
	day := agentBudgetDay(now)
	if d.CreatedByType != store.PrincipalTypeToken || !ok || agentBudgetDay(d.CreatedAt) == day {
		return "", nil
	}
	rec, err := rt.tokens.GetAPITokenByID(ctx, d.CreatedBy)
	if err != nil {
		return "", fmt.Errorf("load requesting token: %w", err)
	}
	if err := rt.bindAgent(ctx, rec); err != nil {
		return "", err
	}
	if rec.AgentID == "" {
		return "", nil
	}
	b, err := budgets.GetAgentBudget(ctx, rec.AgentID, day)
	if err != nil {
		return "", fmt.Errorf("read agent budget: %w", err)
	}
	allowed, err := budgets.ConsumeAgentAction(ctx, rec.AgentID, day, store.AgentActionDeploy, b.MaxDeploysPerDay)
	if err != nil {
		return "", fmt.Errorf("count agent deploy: %w", err)
	}
	if !allowed {
		return fmt.Sprintf("the agent that scheduled this reached its daily cap of %d deploys", b.MaxDeploysPerDay), nil
	}
	return "", nil
}

// visibleScheduledDeploy drops the source app of a promotion the caller could not list themselves.
func (rt *Router) visibleScheduledDeploy(r *http.Request, d store.ScheduledDeploy) scheduledDeployResource {
	out := toScheduledDeployResource(d)
	if d.SourceApp == "" {
		return out
	}
	denied, err := rt.firstDeniedRef(r, AbilityRead, []resourceRef{appRef(d.SourceApp)})
	if err != nil || denied != nil {
		out.SourceApp = ""
	}
	return out
}
