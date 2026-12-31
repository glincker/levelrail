package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/janitor"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// AuditActionAlertAction is the audit action for an alert rule running its action.
const AuditActionAlertAction = "alert.action"

// authorizeRuleAction gates who may attach an action or change when it runs, so a write
// token cannot use an alert rule to escalate. stored is the saved rule, nil for a new one.
func (rt *Router) authorizeRuleAction(w http.ResponseWriter, r *http.Request, app string, rule alerting.Rule, stored *alerting.Rule) bool {
	// ref: c3c1aa55189b
	if rule.Action == "" || (stored != nil && firesNoMoreThan(rule, *stored)) {
		return true
	}
	if alerting.ActionNeedsApp(rule.Action) && rule.ResourceID != resourceIDForApp(app) {
		writeError(w, http.StatusBadRequest, "an app action needs a rule scoped to this app")
		return false
	}
	refusal, err := rt.ruleActionRefusal(r, app, rule.Action)
	if err != nil {
		rt.internalError(w, "api: authorize alert rule action", err, slog.String("name", app))
		return false
	}
	if refusal != "" {
		writeError(w, http.StatusForbidden, refusal)
		return false
	}
	return true
}

// ruleActionRefusal says why the caller may not have action run from a rule of app, or ""
// when a direct deploy of that app (and for cleanup, root) would be allowed.
func (rt *Router) ruleActionRefusal(r *http.Request, app, action string) (string, error) {
	if action == "" {
		return "", nil
	}
	if action == alerting.ActionRunCleanup && !rt.callerHasAbility(r, AbilityRoot) {
		return "a rule with " + action + " needs the root ability", nil
	}
	if app == "" {
		// A server wide rule has no app to judge, so only root may decide.
		if !rt.callerHasAbility(r, AbilityRoot) {
			return "a rule with " + action + " needs the root ability", nil
		}
		return "", nil
	}
	denied, err := rt.firstDeniedRef(r, AbilityDeploy, []resourceRef{appRef(app)})
	if err != nil {
		return "", err
	}
	if denied != nil {
		return "a rule with " + action + " needs the deploy ability on this app", nil
	}
	return rt.agentTargetRefusal(r, refKindApp, AbilityDeploy, app)
}

// firesNoMoreThan is true when next runs its action exactly when stored did, or was only
// switched off. Fields not listed here count as a change, so a new one is refused by default.
func firesNoMoreThan(next, stored alerting.Rule) bool {
	if next.Enabled && !stored.OwnEnabled {
		return false
	}
	stored.Enabled, stored.OwnEnabled = next.Enabled, next.OwnEnabled
	stored.Name, stored.Runbook = next.Name, next.Runbook
	stored.Severity, stored.Labels = next.Severity, next.Labels
	stored.NotifyURL, stored.NotifyKind = next.NotifyURL, next.NotifyKind
	stored.EscalateChannelID, stored.EscalateAfter = next.EscalateChannelID, next.EscalateAfter
	stored.PendingSince, stored.Firing, stored.FiringSince = next.PendingSince, next.Firing, next.FiringSince
	stored.LastEvaluatedAt, stored.LastValue = next.LastEvaluatedAt, next.LastValue
	return reflect.DeepEqual(next, stored)
}

// RunRuleAction implements alerting.ActionRunner through the same lifecycle and janitor paths as the manual calls.
func (rt *Router) RunRuleAction(ctx context.Context, action, resourceID, ruleID string) (string, error) {
	var outcome string
	var err error
	switch action {
	case alerting.ActionRestartApp, alerting.ActionRedeployApp:
		if app, ok := strings.CutPrefix(resourceID, resourceIDForApp("")); ok {
			outcome, err = rt.runAppRuleAction(ctx, action, app)
		} else {
			outcome = "skipped: not an app rule"
		}
	case alerting.ActionRunCleanup:
		outcome, err = rt.runCleanupRuleAction(ctx)
	default:
		outcome, err = "skipped: unknown action", nil
	}
	rt.auditRuleAction(ctx, action, resourceID, ruleID, outcome, err)
	return outcome, err
}

// appActionRefusal names why an app must not be touched by a rule, or "" when it may.
func (rt *Router) appActionRefusal(ctx context.Context, svc store.DesiredService) (string, error) {
	if st, ok := rt.apps.(appProtectionStore); ok {
		p, err := st.GetAppProtection(ctx, svc.Name)
		if err != nil {
			return "", err
		}
		if p != nil {
			return "app is protected", nil
		}
	}
	if env, _, err := rt.protectedEnvironmentOf(ctx, svc.Name); err != nil {
		return "", err
	} else if env.Protected {
		return "app is in a protected environment", nil
	}
	if svc.Suspended {
		return "app is stopped", nil
	}
	if rt.deploySafety != nil {
		status, err := deploy.CheckFreeze(ctx, rt.deploySafety, svc.Name, time.Now())
		if err != nil {
			return "", err
		}
		if status.Frozen {
			return "deploys are frozen", nil
		}
	}
	return "", nil
}

func (rt *Router) runAppRuleAction(ctx context.Context, action, app string) (string, error) {
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if errors.Is(err, store.ErrServiceNotFound) {
		return "skipped: app not found", nil
	}
	if err != nil {
		return "", err
	}
	if why, err := rt.appActionRefusal(ctx, *svc); err != nil {
		return "", err
	} else if why != "" {
		return "skipped: " + why, nil
	}
	if action == alerting.ActionRestartApp {
		if reason, err := rt.protectedRestartReason(ctx, *svc); err != nil {
			return "", err
		} else if reason != "" {
			return "skipped: a restart would release saved changes without approval", nil
		}
		rt.resumeCrashBreaker(app)
		if err := rt.restartService(ctx, app); err != nil {
			return "", err
		}
		if s := rt.appEvents(); s != nil {
			_ = s.AddAppEvent(ctx, store.AppEvent{AppName: app, Kind: store.AppEventRestart, Title: "Restarted by an alert rule", Actor: "system"})
		}
		return "restarted", nil
	}
	if _, held, err := rt.protectedEnvironmentOf(ctx, app); err != nil {
		return "", err
	} else if held {
		return "skipped: deploys to this app need approval", nil
	}
	if _, err := rt.executeConfirmedDeploy(ctx, *svc, svc.Image, confirmedDeployOptions{pull: true, reason: "alert rule action", source: store.DeployAttemptSourceManual}); err != nil {
		return "", err
	}
	return "redeployed", nil
}

func (rt *Router) runCleanupRuleAction(ctx context.Context) (string, error) {
	if rt.janitor == nil || rt.janitorStore == nil {
		return "skipped: cleanup is not configured", nil
	}
	policy, err := janitor.LoadPolicy(ctx, rt.janitorStore)
	if err != nil {
		return "", err
	}
	if !policy.Enabled {
		return "skipped: cleanup policy is off", nil
	}
	if len(rt.activeBuilds()) > 0 {
		return "skipped: a build is running", nil
	}
	rep, err := rt.janitor.Run(ctx, janitor.Options{
		Trigger: janitor.TriggerAutoReclaim, DryRun: policy.DryRun, Force: true,
		Stages: []janitor.Stage{janitor.StageImages, janitor.StageBuildCache},
	})
	if errors.Is(err, janitor.ErrBusy) {
		return "skipped: a cleanup pass is running", nil
	}
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("cleanup reclaimed %d bytes", rep.ReclaimedBytes), nil
}

// auditRuleAction writes one audit row per run, including skipped and failed ones.
func (rt *Router) auditRuleAction(ctx context.Context, action, resourceID, ruleID, outcome string, runErr error) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		return
	}
	status := http.StatusOK
	detail := map[string]string{"action": action, "resource": resourceID, "rule_id": ruleID, "outcome": outcome}
	if runErr != nil {
		status = http.StatusInternalServerError
		detail["error"] = runErr.Error()
	}
	body, _ := json.Marshal(detail)
	entry := store.AuditEntry{
		ID: id, ActorType: "system", ActorID: "alert-rule", ActorName: "alert rule " + ruleID, Ability: AbilityDeploy,
		Method: http.MethodPost, Path: ruleActionAuditPath(ruleID), StatusCode: status,
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: "system", Action: AuditActionAlertAction, Detail: string(body),
	}
	if err := rt.auditLog.SaveAuditEntry(ctx, entry); err != nil {
		rt.logger.Warn("api: save alert action audit failed", slog.String("rule_id", ruleID), slog.String("error", err.Error()))
	}
}

func ruleActionAuditPath(ruleID string) string { return "/api/v1/alert-rules/" + ruleID + "/action" }

// LastRuleAction implements alerting.ActionRunner from the audit row every run leaves.
func (rt *Router) LastRuleAction(ctx context.Context, ruleID string) (time.Time, error) {
	if rt.auditLog == nil {
		return time.Time{}, nil
	}
	rows, err := rt.auditLog.ListAuditEntries(ctx, 1, nil, store.AuditEntryFilter{Path: ruleActionAuditPath(ruleID), Action: AuditActionAlertAction})
	if err != nil || len(rows) == 0 {
		return time.Time{}, err
	}
	at, err := time.Parse(time.RFC3339Nano, rows[0].CreatedAt)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse last rule action time: %w", err)
	}
	return at, nil
}

// RuleActionsEnabled reads the live switch.
func (rt *Router) RuleActionsEnabled(ctx context.Context) bool {
	rs := rt.RuntimeSettings()
	return rs != nil && rs.Bool(ctx, runtimesettings.KeyAlertsRuleActions)
}

// RuleActionCooldown reads the per-rule gap between runs.
func (rt *Router) RuleActionCooldown(ctx context.Context) time.Duration {
	minutes := 30
	if rs := rt.RuntimeSettings(); rs != nil {
		minutes = rs.Int(ctx, runtimesettings.KeyAlertsRuleActionCooldown)
	}
	return time.Duration(minutes) * time.Minute
}
