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
)

type autoPromoteStore interface {
	GetAppAutoPromote(ctx context.Context, app string) (*store.AppAutoPromote, error)
	ListEnabledAppAutoPromotes(ctx context.Context) ([]store.AppAutoPromote, error)
	SaveAppAutoPromote(ctx context.Context, a store.AppAutoPromote) error
	AutoPromoteReleaseSeen(ctx context.Context, app, release string) (bool, error)
	ClaimAutoPromoteRelease(ctx context.Context, app, release string) (bool, error)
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
	if source.ProjectID == "" || env.ProjectID != source.ProjectID || target.ProjectID != env.ProjectID || target.EnvironmentID != env.ID {
		return res, errAutoPromoteNoTarget
	}
	return promoteResolution{source: *source, target: *target, env: env}, nil
}

// autoPromoteAllowed re-checks, on every pass, that whoever turned the switch
// on may still deploy both apps. A revoked or expired caller stops it.
func (rt *Router) autoPromoteAllowed(ctx context.Context, s store.AppAutoPromote, envID string) (bool, error) {
	var abilities []string
	switch s.EnabledByType {
	case store.PrincipalTypeUser:
		if rt.auth == nil {
			return false, nil
		}
		// A due time-boxed role must end before its abilities are trusted.
		if rt.roles != nil {
			if _, err := rt.roles.RevertExpiredRoleGrants(ctx, s.EnabledByID, time.Now()); err != nil {
				return false, fmt.Errorf("revert expired roles: %w", err)
			}
		}
		u, err := rt.auth.GetUserByID(ctx, s.EnabledByID)
		if errors.Is(err, store.ErrUserNotFound) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("load enabling user: %w", err)
		}
		abilities = u.Abilities
	case store.PrincipalTypeToken:
		rec, err := rt.tokens.GetAPITokenByID(ctx, s.EnabledByID)
		if errors.Is(err, store.ErrAPITokenNotFound) {
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("load enabling token: %w", err)
		}
		if rec.RevokedAt != nil || rec.AgentName != "" || (rec.ExpiresAt != nil && !rec.ExpiresAt.After(time.Now())) {
			return false, nil
		}
		gone, err := rt.tokenOwnerGone(ctx, rec)
		if err != nil {
			return false, fmt.Errorf("check token owner: %w", err)
		}
		if gone {
			return false, nil
		}
		abilities = rt.clampToOwnerAbilities(ctx, rec.OwnerUserID, rec.Abilities)
	default:
		return false, nil
	}
	policies, err := rt.policies.ListPoliciesForPrincipal(ctx, s.EnabledByType, s.EnabledByID)
	if err != nil {
		return false, fmt.Errorf("list policies: %w", err)
	}
	c := &refCaller{principalType: s.EnabledByType, principalID: s.EnabledByID, abilities: abilities, policies: policies}
	for _, ref := range []struct {
		ability string
		ref     resourceRef
	}{{AbilityDeploy, appRef(s.AppName)}, {AbilityDeploy, appRef(s.TargetApp)}, {AbilityRead, environmentRef(envID)}} {
		ok, err := rt.refAllowed(ctx, c, ref.ability, ref.ref)
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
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
	if ev.release == "" {
		ev.release = ev.image
	}
	f := core.AutoPromoteFacts{Release: ev.release, TargetProtected: productionLike(res.env)}
	if f.AlreadyPromoted, err = st.AutoPromoteReleaseSeen(ctx, s.AppName, ev.release); err != nil {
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
	f.DeployRunning = rt.hasRunningDeployAttempt(ctx, s.AppName) || rt.hasRunningDeployAttempt(ctx, s.TargetApp)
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
		}
	}
	ev.verdict = core.JudgeAutoPromote(f)
	return ev, nil
}

// runAutoPromote acts on a promote or hold verdict. The release is claimed
// first, so a crash or failure can never promote it a second time.
func (rt *Router) runAutoPromote(ctx context.Context, st autoPromoteStore, s store.AppAutoPromote, ev autoPromoteEval) error {
	ok, err := st.ClaimAutoPromoteRelease(ctx, s.AppName, ev.release)
	if err != nil || !ok {
		return err
	}
	out := store.AppAutoPromote{
		AppName: s.AppName, LastTarget: s.TargetApp, LastRelease: ev.release,
		LastResult: autoPromoteResultFailed, LastAt: store.FormatAuditTime(time.Now()),
	}
	if ev.res.target.Image == ev.image {
		out.LastResult = autoPromoteResultUpToDate
	} else {
		rt.executeAutoPromote(ctx, s, ev, &out)
	}
	done := context.WithoutCancel(ctx)
	rt.auditSystemEvent(done, autoPromoteActorName, autoPromoteAuditAction, fmt.Sprintf("%s to %s: %s (enabled by %s)",
		s.AppName, s.TargetApp, out.LastResult, s.EnabledByName))
	return st.SetAppAutoPromoteResult(done, out)
}

// executeAutoPromote runs the deploy gates, then holds or deploys, filling out.
func (rt *Router) executeAutoPromote(ctx context.Context, s store.AppAutoPromote, ev autoPromoteEval, out *store.AppAutoPromote) {
	if status, msg := rt.enforceImageSignatureFor(ctx, s.TargetApp, ev.image); status != 0 {
		out.LastDetail = msg
		return
	}
	refusal, contractDone := rt.envContractDeployRefusal(ctx, &ev.res.target, appEventActorSystem)
	if refusal != "" {
		out.LastDetail = refusal
		return
	}
	if ev.verdict.Action == core.AutoPromoteHold {
		id, err := rt.holdAutoPromotion(ctx, s, ev)
		if err != nil {
			out.LastDetail = err.Error()
			return
		}
		out.LastResult, out.LastApprovalID = autoPromoteResultPending, id
	} else {
		if err := rt.deployAutoPromotion(ctx, ev); err != nil {
			out.LastDetail = err.Error()
			return
		}
		out.LastResult = autoPromoteResultPromoted
	}
	contractDone()
}

// holdAutoPromotion files the normal approval, attributed to whoever enabled
// the switch so that person cannot also approve it.
func (rt *Router) holdAutoPromotion(ctx context.Context, s store.AppAutoPromote, ev autoPromoteEval) (string, error) {
	snapshot, err := promoteEnvSnapshot(ev.res.source, ev.res.target, false)
	if err != nil {
		return "", fmt.Errorf("snapshot env: %w", err)
	}
	releaseID := ""
	if ev.rel != nil {
		releaseID = ev.rel.ID
	}
	a, err := rt.fileDeployApproval(ctx, s.EnabledByType, s.EnabledByID, s.EnabledByName+" ("+autoPromoteActorName+")", ev.res.env,
		s.TargetApp, s.AppName, store.DeployApprovalActionPromote, ev.image, deployApprovalOptions{promoteEnv: snapshot, releaseID: releaseID})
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

// StartAutoPromoteSweep runs the sweep until ctx is done, rereading its settings each round.
func (rt *Router) StartAutoPromoteSweep(ctx context.Context) {
	go func() {
		// A paused sweep still wakes to notice the setting changed.
		idle := time.Minute
		for {
			interval := rt.autoPromoteDuration(ctx, runtimesettings.KeyAutoPromoteInterval)
			wait := interval
			if wait < time.Second {
				wait = idle
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			if interval < time.Second {
				continue
			}
			tick, cancel := ctx, context.CancelFunc(func() {})
			if d := rt.autoPromoteDuration(ctx, runtimesettings.KeyAutoPromoteTickTimeout); d > 0 {
				tick, cancel = context.WithTimeout(ctx, d)
			}
			rt.sweepAutoPromote(tick)
			cancel()
		}
	}()
}
