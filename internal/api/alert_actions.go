package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/janitor"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// AuditActionAlertAction is the audit action for an alert rule running its action.
const AuditActionAlertAction = "alert.action"

// authorizeRuleAction gates who may attach an action: it is a deploy or root level
// change, so a write token cannot use an alert rule to escalate. prev is the stored action.
func (rt *Router) authorizeRuleAction(w http.ResponseWriter, r *http.Request, app string, rule alerting.Rule, prev string) bool {
	// ref: c3c1aa55189b
	if rule.Action == "" || rule.Action == prev {
		return true
	}
	if alerting.ActionNeedsApp(rule.Action) && rule.ResourceID != app {
		writeError(w, http.StatusBadRequest, "an app action needs a rule scoped to this app")
		return false
	}
	need := AbilityDeploy
	if rule.Action == alerting.ActionRunCleanup {
		need = AbilityRoot
	}
	if !rt.callerHasAbility(r, need) {
		writeError(w, http.StatusForbidden, "attaching "+rule.Action+" to a rule needs the "+need+" ability")
		return false
	}
	return true
}

// RunRuleAction implements alerting.ActionRunner through the same lifecycle and janitor paths as the manual calls.
func (rt *Router) RunRuleAction(ctx context.Context, action, resourceID, ruleID string) (string, error) {
	var outcome string
	var err error
	switch action {
	case alerting.ActionRestartApp, alerting.ActionRedeployApp:
		outcome, err = rt.runAppRuleAction(ctx, action, resourceID)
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
		Method: http.MethodPost, Path: "/api/v1/alert-rules/" + ruleID + "/action", StatusCode: status,
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: "system", Action: AuditActionAlertAction, Detail: string(body),
	}
	if err := rt.auditLog.SaveAuditEntry(ctx, entry); err != nil {
		rt.logger.Warn("api: save alert action audit failed", slog.String("rule_id", ruleID), slog.String("error", err.Error()))
	}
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
