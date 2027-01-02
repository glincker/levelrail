package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	autoPromoteAuditAction = "app.promote.auto"
	autoPromoteActorName   = "auto-promote"

	autoPromoteResultPromoted = "promoted"
	autoPromoteResultPending  = "approval_pending"
	autoPromoteResultUpToDate = "up_to_date"
	autoPromoteResultFailed   = "failed"
	autoPromoteResultClaimed  = "claimed"
)

type autoPromoteStore interface {
	GetAppAutoPromote(ctx context.Context, app string) (*store.AppAutoPromote, error)
	ListEnabledAppAutoPromotes(ctx context.Context) ([]store.AppAutoPromote, error)
	SaveAppAutoPromote(ctx context.Context, a store.AppAutoPromote) error
	AutoPromoteReleaseSeen(ctx context.Context, app, release string, maxAttempts int) (bool, error)
	ClaimAutoPromoteRelease(ctx context.Context, c store.AppAutoPromote, maxAttempts int) (bool, error)
	FinishAutoPromoteRelease(ctx context.Context, app, release string, done bool) error
	AddAutoPromoteReleasePeople(ctx context.Context, app, release string, userIDs []string) error
	ListAutoPromoteReleasePeople(ctx context.Context, app, release string) ([]string, error)
	SetAppAutoPromoteResult(ctx context.Context, a store.AppAutoPromote) error
}

// autoPromoteEval is one app's current release as the decider saw it.
type autoPromoteEval struct {
	res     promoteResolution
	rel     *store.Release
	image   string
	release string
	soak    PromoteSoak
	verdict core.AutoPromoteVerdict
	detail  string
}

var errAutoPromoteNoTarget = errors.New("the next environment or its target app changed; turn auto-promote off and on again")

func (rt *Router) autoPromoteDuration(ctx context.Context, key string) time.Duration {
	// ref: 79055a2263f7
	d, err := time.ParseDuration(strings.TrimSpace(rt.runtimeSettings.String(ctx, key)))
	if err != nil || d < 0 {
		return 0
	}
	return d
}

func (rt *Router) autoPromoteSoakRequired(ctx context.Context) time.Duration {
	return max(rt.autoPromoteDuration(ctx, runtimesettings.KeyAutoPromoteMinSoak), PromoteSoakRequired(ctx, rt.runtimeSettings))
}

func productionLike(env store.Environment) bool {
	return env.Protected || env.Kind == store.EnvironmentKindProduction || strings.EqualFold(env.Name, "production")
}

// autoPromoteTarget resolves the stored target and requires it to still sit in the next environment.
func (rt *Router) autoPromoteTarget(ctx context.Context, s store.AppAutoPromote) (promoteResolution, error) {
	var res promoteResolution
	source, err := rt.apps.GetDesiredService(ctx, s.AppName)
	if err != nil {
		return res, fmt.Errorf("load app: %w", err)
	}
	next, _ := rt.nextEnvironment(ctx, *source)
	if next == "" {
		return res, errAutoPromoteNoTarget
	}
	env, err := rt.environments.GetEnvironment(ctx, next)
	if err != nil {
		return res, fmt.Errorf("load environment: %w", err)
	}
	target, err := rt.apps.GetDesiredService(ctx, s.TargetApp)
	if errors.Is(err, store.ErrServiceNotFound) {
		return res, errAutoPromoteNoTarget
	}
	if err != nil {
		return res, fmt.Errorf("load target: %w", err)
	}
	sourceProject, err := rt.appProject(ctx, *source)
	if err != nil {
		return res, err
	}
	targetProject, err := rt.appProject(ctx, *target)
	if err != nil {
		return res, err
	}
	if sourceProject == "" || env.ProjectID != sourceProject || targetProject != env.ProjectID || target.EnvironmentID != env.ID {
		return res, errAutoPromoteNoTarget
	}
	return promoteResolution{source: *source, target: *target, env: env}, nil
}

// autoPromoteAllowed re-checks, on every pass, that whoever turned the switch
// on may still deploy both apps. A revoked or expired caller stops it.
func (rt *Router) autoPromoteAllowed(ctx context.Context, s store.AppAutoPromote, envID string) (bool, error) {
	return rt.principalMayPromote(ctx, s, envID, false)
}

// principalMayPromote re-resolves a stored user or token from scratch. An agent token passes only
// when agentsToo is set, and then has to clear the live agent gates a promote request would meet.
func (rt *Router) principalMayPromote(ctx context.Context, s store.AppAutoPromote, envID string, agentsToo bool) (bool, error) {
	abilities, _, ok, err := rt.principalAbilities(ctx, s, agentsToo)
	if err != nil || !ok {
		return false, err
	}
	policies, err := rt.principalPolicies(ctx, s.EnabledByType, s.EnabledByID)
	if err != nil {
		return false, fmt.Errorf("list policies: %w", err)
	}
	c := &refCaller{principalType: s.EnabledByType, principalID: s.EnabledByID, abilities: abilities, policies: policies}
	type need struct {
		ability string
		ref     resourceRef
	}
	needs := []need{{AbilityDeploy, appRef(s.AppName)}, {AbilityDeploy, appRef(s.TargetApp)}}
	if envID != "" { // an app outside any environment has nothing to read
		needs = append(needs, need{AbilityRead, environmentRef(envID)})
	}
	for _, ref := range needs {
		ok, err := rt.refAllowed(ctx, c, ref.ability, ref.ref)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// principalAbilities loads what a stored user or token may do now. ok false means it may not act at all.
// rec is the token's record, nil for a user.
func (rt *Router) principalAbilities(ctx context.Context, s store.AppAutoPromote, agentsToo bool) (abilities []string, rec *store.APIToken, ok bool, err error) {
	switch s.EnabledByType {
	case store.PrincipalTypeUser:
		if rt.auth == nil {
			return nil, nil, false, nil
		}
		// A due time-boxed role must end before its abilities are trusted.
		if rt.roles != nil {
			if _, err := rt.roles.RevertExpiredRoleGrants(ctx, s.EnabledByID, time.Now()); err != nil {
				return nil, nil, false, fmt.Errorf("revert expired roles: %w", err)
			}
		}
		if rt.accountDisabled(ctx, s.EnabledByID) {
			return nil, nil, false, nil
		}
		u, err := rt.auth.GetUserByID(ctx, s.EnabledByID)
		if errors.Is(err, store.ErrUserNotFound) {
			return nil, nil, false, nil
		}
		if err != nil {
			return nil, nil, false, fmt.Errorf("load enabling user: %w", err)
		}
		abilities = u.Abilities
	case store.PrincipalTypeToken:
		rec, err = rt.tokens.GetAPITokenByID(ctx, s.EnabledByID)
		if errors.Is(err, store.ErrAPITokenNotFound) {
			return nil, nil, false, nil
		}
		if err != nil {
			return nil, nil, false, fmt.Errorf("load enabling token: %w", err)
		}
		if agentsToo {
			if ok, err := rt.agentMayPromote(ctx, rec, s.AppName); err != nil || !ok {
				return nil, nil, false, err
			}
		} else if rec.AgentName != "" {
			return nil, nil, false, nil
		}
		if rec.RevokedAt != nil || (rec.ExpiresAt != nil && !rec.ExpiresAt.After(time.Now())) {
			return nil, nil, false, nil
		}
		// A narrowed or foreign-instance token may not stand in for a person.
		if rt.tokenSiteScoped(ctx, rec.ID) {
			return nil, nil, false, nil
		}
		if rt.tokenStackScoped(ctx, rec.ID) {
			// Only a delete has a route a stack token may use itself.
			if pattern, _ := ctx.Value(agentRouteKey{}).(string); pattern != deleteRoutePattern {
				return nil, nil, false, nil
			}
			if ok, err := rt.stackTokenMayDeleteApp(ctx, rec.ID, s.AppName); err != nil || !ok {
				return nil, nil, false, err
			}
		}
		if rt.instance != nil {
			info, err := rt.instanceInfo(ctx)
			if err != nil {
				return nil, nil, false, fmt.Errorf("load instance identity: %w", err)
			}
			ok, err := rt.instance.BindOrCheckToken(ctx, rec.ID, info.InstanceID, "")
			if err != nil && !ok {
				return nil, nil, false, fmt.Errorf("check token instance: %w", err)
			}
			if !ok {
				return nil, nil, false, nil
			}
		}
		gone, err := rt.tokenOwnerGone(ctx, rec)
		if err != nil {
			return nil, nil, false, fmt.Errorf("check token owner: %w", err)
		}
		if gone {
			return nil, nil, false, nil
		}
		abilities = rt.clampToOwnerAbilities(ctx, rec.OwnerUserID, rec.Abilities)
	default:
		return nil, nil, false, nil
	}
	return abilities, rec, true, nil
}

// evaluateAutoPromote gathers the facts and asks the decider. It changes nothing.
func (rt *Router) evaluateAutoPromote(ctx context.Context, st autoPromoteStore, s store.AppAutoPromote) (autoPromoteEval, error) {
	var ev autoPromoteEval
	res, err := rt.autoPromoteTarget(ctx, s)
	if err != nil {
		return ev, err
	}
	ev.res = res
	ev.rel = rt.promotionRelease(ctx, res.source)
	ev.image, ev.release = rt.promotionHoldImage(ctx, res.source, ev.rel)
	// A tag can move under us, so only a release id or a digest names a release.
	if ev.release == "" {
		ev.release = docker.ImageDigestOf(ev.image)
	}
	f := core.AutoPromoteFacts{Release: ev.release, Unpinned: ev.release == "" && ev.image != "", TargetProtected: productionLike(res.env)}
	if f.AlreadyPromoted, err = st.AutoPromoteReleaseSeen(ctx, s.AppName, ev.release, rt.autoPromoteMaxAttempts(ctx)); err != nil {
		return ev, err
	}
	if f.Allowed, err = rt.autoPromoteAllowed(ctx, s, res.env.ID); err != nil {
		return ev, err
	}
	soakStore, ok := rt.apps.(PromoteSoakStore)
	if !ok {
		return ev, errors.New("this store cannot measure healthy time")
	}
	if ev.soak, err = EvaluatePromoteSoak(ctx, soakStore, s.AppName, rt.autoPromoteSoakRequired(ctx), time.Now()); err != nil {
		return ev, err
	}
	f.Healthy, f.RemainingSeconds = ev.soak.Healthy, ev.soak.RemainingSeconds
	for _, app := range []string{s.AppName, s.TargetApp} {
		running, err := rt.runningDeployAttempt(ctx, app)
		if err != nil {
			return ev, fmt.Errorf("check running deploy: %w", err)
		}
		f.DeployRunning = f.DeployRunning || running
	}
	blockers, err := rt.promoteBlockers(ctx, res.source)
	if err != nil {
		return ev, err
	}
	blockers = append(blockers, rt.promoteVulnBlockers(ctx, s.AppName, ev.image, res.env.Protected)...)
	f.Blocked, ev.detail = len(blockers) > 0, strings.Join(blockers, "; ")
	if rt.deploySafety != nil {
		status, err := deploy.CheckFreeze(ctx, rt.deploySafety, s.TargetApp, time.Now())
		if err != nil {
			return ev, fmt.Errorf("check freeze: %w", err)
		}
		f.Frozen = status.Frozen
	}
	if guard, ok := rt.apps.(appProtectionStore); ok {
		p, err := guard.GetAppProtection(ctx, s.TargetApp)
		if err != nil {
			return ev, fmt.Errorf("check app protection: %w", err)
		}
		if p != nil {
			f.Blocked, ev.detail = true, "target app is protected"
			if p.Held {
				ev.detail = p.Reason
			}
		}
	}
	ev.verdict = core.JudgeAutoPromote(f)
	return ev, nil
}

func (rt *Router) autoPromoteMaxAttempts(ctx context.Context) int {
	return int(rt.runtimeSettings.Limit(ctx, runtimesettings.KeyAutoPromoteMaxAttempts))
}

func (rt *Router) auditAutoPromote(ctx context.Context, s store.AppAutoPromote, result string) {
	rt.auditSystemEvent(ctx, autoPromoteActorName, autoPromoteAuditAction, fmt.Sprintf("%s to %s: %s (enabled by %s)",
		s.AppName, s.TargetApp, result, s.EnabledByName))
}

// runAutoPromote acts on a promote or hold verdict. The release is claimed
// first; only a transient failure leaves it open for a bounded retry.
func (rt *Router) runAutoPromote(ctx context.Context, st autoPromoteStore, s store.AppAutoPromote, ev autoPromoteEval) error {
	out := store.AppAutoPromote{
		AppName: s.AppName, LastTarget: s.TargetApp, LastRelease: ev.release,
		LastResult: autoPromoteResultClaimed, LastAt: store.FormatAuditTime(time.Now()),
	}
	ok, err := st.ClaimAutoPromoteRelease(ctx, out, rt.autoPromoteMaxAttempts(ctx))
	if err != nil || !ok {
		return err
	}
	rt.auditAutoPromote(ctx, s, autoPromoteResultClaimed)
	out.LastResult = autoPromoteResultFailed
	terminal := true
	if ev.res.target.Image == ev.image {
		out.LastResult = autoPromoteResultUpToDate
	} else {
		terminal = rt.executeAutoPromote(ctx, st, s, ev, &out)
	}
	done := context.WithoutCancel(ctx)
	rt.auditAutoPromote(done, s, out.LastResult)
	if err := st.FinishAutoPromoteRelease(done, s.AppName, ev.release, terminal); err != nil {
		return err
	}
	return st.SetAppAutoPromoteResult(done, out)
}

// executeAutoPromote runs the deploy gates, then holds or deploys, filling out.
// It returns false when the failure may pass on its own.
func (rt *Router) executeAutoPromote(ctx context.Context, st autoPromoteStore, s store.AppAutoPromote, ev autoPromoteEval, out *store.AppAutoPromote) bool {
	if msg, err := rt.bindMountRequesterRefusal(ctx, ev.res.target.BindMounts, s.AppName, s.EnabledByType, s.EnabledByID); err != nil {
		out.LastDetail = err.Error()
		return false
	} else if msg != "" {
		out.LastDetail = msg
		return true
	}
	if status, msg := rt.enforceImageSignatureFor(ctx, s.TargetApp, ev.image); status != 0 {
		out.LastDetail = msg
		return false
	}
	refusal, contractDone := rt.envContractDeployRefusal(ctx, &ev.res.target, appEventActorSystem)
	if refusal != "" {
		out.LastDetail = refusal
		return true
	}
	people, err := rt.autoPromotePeople(ctx, st, s, ev)
	if err != nil {
		out.LastDetail = err.Error()
		return false
	}
	if ev.verdict.Action == core.AutoPromoteHold {
		id, err := rt.holdAutoPromotion(ctx, s, ev, people)
		if err != nil {
			out.LastDetail = err.Error()
			return false
		}
		out.LastResult, out.LastApprovalID = autoPromoteResultPending, id
	} else {
		// Recorded first: once deployed, the next step up must know who was behind it.
		if err := st.AddAutoPromoteReleasePeople(ctx, s.TargetApp, ev.release, people); err != nil {
			out.LastDetail = err.Error()
			return false
		}
		if err := rt.deployAutoPromotion(ctx, ev); err != nil {
			out.LastDetail = err.Error()
			return errors.Is(err, store.ErrDesiredImageRefused)
		}
		out.LastResult = autoPromoteResultPromoted
	}
	contractDone()
	return true
}

// holdAutoPromotion files the normal approval, attributed to whoever enabled
// the switch; they and everyone behind the release cannot approve it.
func (rt *Router) holdAutoPromotion(ctx context.Context, s store.AppAutoPromote, ev autoPromoteEval, people []string) (string, error) {
	snapshot, err := rt.promoteEnvSnapshot(ctx, ev.res.source, ev.res.target, false)
	if err != nil {
		return "", fmt.Errorf("snapshot env: %w", err)
	}
	releaseID := ""
	if ev.rel != nil {
		releaseID = ev.rel.ID
	}
	a, err := rt.fileDeployApproval(ctx, s.EnabledByType, s.EnabledByID, s.EnabledByName+" ("+autoPromoteActorName+")", ev.res.env,
		s.TargetApp, s.AppName, store.DeployApprovalActionPromote, ev.image,
		deployApprovalOptions{promoteEnv: snapshot, releaseID: releaseID, coRequesters: people})
	if err != nil {
		return "", err
	}
	return a.ID, nil
}

func (rt *Router) deployAutoPromotion(ctx context.Context, ev autoPromoteEval) error {
	updated, err := rt.applyPromotion(ctx, ev.res, ev.rel, ev.image, false, autoPromoteActorName)
	if err != nil {
		return err
	}
	if st := rt.promotions(); st != nil {
		rt.savePromotion(ctx, st, store.EnvironmentPromotion{
			ProjectID: ev.res.env.ProjectID, FromEnvironmentID: ev.res.source.EnvironmentID, ToEnvironmentID: ev.res.env.ID,
			ActorType: "system", ActorName: autoPromoteActorName,
			Apps: []store.PromotionApp{promotionApp(ev.res.source, ev.res.target, updated, promotionResultPromoted)},
		})
	}
	rt.nudgeReconciler()
	return nil
}

// sweepAutoPromote checks every enabled app once. Any error skips that app.
func (rt *Router) sweepAutoPromote(ctx context.Context) {
	st, ok := rt.apps.(autoPromoteStore)
	if !ok {
		return
	}
	enabled, err := st.ListEnabledAppAutoPromotes(ctx)
	if err != nil {
		rt.logger.Warn("api: auto-promote: list failed", slog.String("error", err.Error()))
		return
	}
	for _, s := range enabled {
		if ctx.Err() != nil {
			return
		}
		if err := rt.sweepOneAutoPromote(ctx, st, s); err != nil {
			rt.logger.Warn("api: auto-promote: skipped", slog.String("name", s.AppName), slog.String("error", err.Error()))
		}
	}
}

func (rt *Router) sweepOneAutoPromote(ctx context.Context, st autoPromoteStore, s store.AppAutoPromote) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v", p)
		}
	}()
	ev, err := rt.evaluateAutoPromote(ctx, st, s)
	if err != nil || ev.verdict.Action == core.AutoPromoteWait {
		return err
	}
	return rt.runAutoPromote(ctx, st, s, ev)
}

// StartAutoPromoteSweep arms the sweep until ctx is done, rereading its settings each round.
func (rt *Router) StartAutoPromoteSweep(ctx context.Context) {
	every := func(ctx context.Context) time.Duration {
		return rt.autoPromoteDuration(ctx, runtimesettings.KeyAutoPromoteInterval)
	}
	// A paused sweep still wakes to notice the setting changed.
	wait := func(ctx context.Context) time.Duration {
		if d := every(ctx); d >= time.Second {
			return d
		}
		return time.Minute
	}
	footprint.AfterVar(ctx, wait(ctx), wait, func(ctx context.Context) {
		if every(ctx) < time.Second {
			return
		}
		tick, cancel := ctx, context.CancelFunc(func() {})
		if d := rt.autoPromoteDuration(ctx, runtimesettings.KeyAutoPromoteTickTimeout); d > 0 {
			tick, cancel = context.WithTimeout(ctx, d)
		}
		defer cancel()
		rt.sweepAutoPromote(tick)
	})
}
