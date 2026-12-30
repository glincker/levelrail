package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"unicode"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type copyAlertRulesRequest struct {
	Targets []string `json:"targets"`
	DryRun  bool     `json:"dry_run"`
}

type copyAlertRuleSkip struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

type copyAlertRulesResult struct {
	App     string              `json:"app"`
	Status  string              `json:"status"`
	Message string              `json:"message,omitempty"`
	Added   []string            `json:"added"`
	Skipped []copyAlertRuleSkip `json:"skipped"`
}

type copyAlertRulesResponse struct {
	DryRun  bool                   `json:"dry_run"`
	Results []copyAlertRulesResult `json:"results"`
}

// authorizeCopySource requires read on the source app, answering like the resource gate does.
func (rt *Router) authorizeCopySource(w http.ResponseWriter, r *http.Request, p bulkPrincipal, name string) bool {
	// ref: 494592119390
	pt := store.PrincipalTypeUser
	if p.actorType == "token" {
		pt = store.PrincipalTypeToken
	}
	resource := "app:" + name
	allowed, hidden, err := rt.authorizeResourceInEnvironment(r.Context(), pt, p.actorID, p.abilities, p.policies, AbilityRead, resource)
	switch {
	case err != nil:
		rt.internalError(w, "api: copy alert rules: authorize source", err, slog.String("name", name))
	case hidden:
		writeError(w, http.StatusNotFound, hiddenResourceMessage(resource))
	case !allowed:
		writeError(w, http.StatusForbidden, "you cannot read this app")
	default:
		return true
	}
	return false
}

// handleCopyAlertRules handles POST /api/v1/apps/{name}/alerts/copy: write on the source (route gate)
// plus read on it, since a write grant does not imply read, and write on each target.
func (rt *Router) handleCopyAlertRules(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	p, err := rt.bulkPrincipal(r)
	if err != nil {
		rt.internalError(w, "api: copy alert rules: resolve caller", err)
		return
	}
	if !rt.authorizeCopySource(w, r, p, name) {
		return
	}
	if rt.alertRules == nil {
		writeError(w, http.StatusNotImplemented, "alerting is not configured on this control plane")
		return
	}
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: copy alert rules: load app", err, slog.String("name", name))
		return
	}

	var req copyAlertRulesRequest
	if !decodeReq(w, r, &req) {
		return
	}
	targets := slices.Clone(req.Targets)
	slices.Sort(targets)
	targets = slices.DeleteFunc(slices.Compact(targets), func(t string) bool { return t == "" || t == name })
	if len(targets) == 0 {
		writeError(w, http.StatusBadRequest, "targets must name at least one other app")
		return
	}
	if maxN := rt.bulkLimit(r.Context(), runtimesettings.KeyBulkMaxApps); len(targets) > maxN {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("too many apps (%d, max %d)", len(targets), maxN))
		return
	}

	rules, err := rt.alertRules.ListRulesForResource(r.Context(), resourceIDForApp(name))
	if err != nil {
		rt.internalError(w, "api: copy alert rules: list source rules", err, slog.String("name", name))
		return
	}
	rules = append(rules, rt.domainScopedAlertRules(r.Context(), svc)...)
	owned, err := rt.databaseScopedAlertRules(r, name)
	if err != nil {
		rt.internalError(w, "api: copy alert rules: list database rules", err, slog.String("name", name))
		return
	}
	rules = append(rules, owned...)

	resp := copyAlertRulesResponse{DryRun: req.DryRun, Results: make([]copyAlertRulesResult, 0, len(targets))}
	for _, target := range targets {
		resp.Results = append(resp.Results, rt.copyAlertRulesTo(r, p, name, target, rules, req.DryRun))
	}
	writeJSON(w, http.StatusOK, resp)
}

func (rt *Router) copyAlertRulesTo(r *http.Request, p bulkPrincipal, source, target string, rules []alerting.Rule, dryRun bool) (res copyAlertRulesResult) {
	ctx := r.Context()
	res = copyAlertRulesResult{App: target, Status: bulkStatusOK, Added: []string{}, Skipped: []copyAlertRuleSkip{}}
	fail := func(status, message string) copyAlertRulesResult {
		res.Status, res.Message = status, message
		return res
	}
	internal := func(what string, err error) copyAlertRulesResult {
		rt.logger.Error("api: copy alert rules: "+what, slog.String("error", err.Error()), slog.String("name", target))
		return fail(bulkStatusError, "internal error")
	}
	// An app the caller cannot see answers like a missing one.
	if !p.allowed(AbilityRead, target) {
		return fail(bulkStatusNotFound, "app not found")
	}
	if !p.allowed(AbilityWrite, target) {
		return fail(bulkStatusDenied, "your account lacks write on this app")
	}
	if reason, err := rt.agentTargetRefusal(r, refKindApp, AbilityWrite, target); err != nil {
		return internal("check agent access", err)
	} else if reason != "" {
		return fail(bulkStatusDenied, reason)
	}
	if ok, err := rt.agentMayActOnApps(r, AbilityWrite, "POST /api/v1/apps/{name}/alerts", target); err != nil {
		return internal("agent gate", err)
	} else if !ok {
		return fail(bulkStatusDenied, "agent limits do not allow changes to this app")
	}
	defer lockAppName(target)()
	if _, err := rt.apps.GetDesiredService(ctx, target); errors.Is(err, store.ErrServiceNotFound) {
		return fail(bulkStatusNotFound, "app not found")
	} else if err != nil {
		return internal("load app", err)
	}
	existing, err := rt.alertRules.ListRulesForResource(ctx, resourceIDForApp(target))
	if err != nil {
		return internal("list rules", err)
	}
	owned, err := rt.alertRules.ListRulesByOwnerApp(ctx, target)
	if err != nil {
		return internal("list database rules", err)
	}
	for _, e := range owned {
		if databaseScopedRule(target, e) {
			existing = append(existing, e)
		}
	}
	have := make(map[string]bool, len(existing))
	for _, e := range existing {
		have[string(e.Kind)+"\x00"+e.Name] = true
	}

	// Deferred so rules saved before a later failure are still published and audited.
	defer func() {
		if !dryRun && len(res.Added) > 0 {
			rt.changes.Publish(changeAlerts, target)
			rt.recordBulkAudit(ctx, r, p, AbilityWrite, "alerts-copy", target)
		}
	}()

	for _, rule := range rules {
		key := string(rule.Kind) + "\x00" + rule.Name
		if have[key] {
			res.Skipped = append(res.Skipped, copyAlertRuleSkip{rule.Name, "a rule with this name and kind already exists"})
			continue
		}
		reason, err := rt.alertRuleCopyRefusal(ctx, r, p, source, target, rule)
		if err != nil {
			return internal("check rule", err)
		}
		if reason != "" {
			res.Skipped = append(res.Skipped, copyAlertRuleSkip{rule.Name, reason})
			continue
		}
		if !dryRun {
			if err := rt.saveAlertRuleCopy(ctx, target, rule); err != nil {
				return internal("save rule", err)
			}
		}
		have[key] = true
		res.Added = append(res.Added, rule.Name)
	}
	return res
}

// alertRuleCopyRefusal says why a rule must not be copied to target, or "" when it may.
func (rt *Router) alertRuleCopyRefusal(ctx context.Context, r *http.Request, p bulkPrincipal, source, target string, rule alerting.Rule) (string, error) {
	database := databaseScopedRule(source, rule)
	if database {
		svc, err := rt.apps.GetDesiredService(ctx, target)
		if err != nil {
			return "", fmt.Errorf("load target app: %w", err)
		}
		if !slices.Contains(svc.DatabaseRefs(), strings.TrimPrefix(rule.ResourceID, dbauthz.ResourcePrefix)) {
			return "tied to a database the target app does not link", nil
		}
	}
	switch {
	case strings.ContainsFunc(rule.Name, unicode.IsControl):
		return msgRuleNameControlChars, nil
	case !database && rule.ResourceID != resourceIDForApp(source):
		return "tied to a domain of the source app", nil
	case rule.ScheduledTaskID != "":
		return "tied to a scheduled task of the source app", nil
	case rule.BackupVolumeName != "" || rule.BackupServiceName != "":
		return "tied to a volume of the source app", nil
	case rule.BackupDatabaseName != "" || rule.Kind == alerting.KindBackupMissing:
		return "tied to a database", nil
	case rule.ChannelID == "" && rule.NotifyURL != "" && !rt.callerHasAbility(r, AbilityReadSensitive):
		return "has its own notification URL, copying it needs read:sensitive", nil
	}
	if rule.Action != "" {
		if rule.Action == alerting.ActionRunCleanup && !rt.callerHasAbility(r, AbilityRoot) {
			return "its action needs the root ability", nil
		}
		if alerting.ActionNeedsApp(rule.Action) && !p.allowed(AbilityDeploy, target) {
			return "its action needs deploy on this app", nil
		}
		if why, err := rt.ruleActionRefusal(r, target, rule.Action); why != "" || err != nil {
			return why, err
		}
	}
	for _, id := range []string{rule.ChannelID, rule.EscalateChannelID} {
		if id == "" {
			continue
		}
		const refused = "this app cannot use its notification channel"
		if rt.notificationChannels == nil {
			return refused, nil
		}
		c, err := rt.notificationChannels.GetNotificationChannel(ctx, id)
		if errors.Is(err, alerting.ErrNotificationChannelNotFound) {
			return refused, nil
		}
		if err != nil {
			return "", fmt.Errorf("look up channel: %w", err)
		}
		ok, err := rt.channelServesApp(ctx, c, target)
		if err != nil {
			return "", fmt.Errorf("resolve app project: %w", err)
		}
		if !ok {
			return refused, nil
		}
	}
	return "", nil
}

func (rt *Router) saveAlertRuleCopy(ctx context.Context, target string, rule alerting.Rule) error {
	id, err := alerting.NewRuleID()
	if err != nil {
		return fmt.Errorf("generate rule id: %w", err)
	}
	rule.ID = id
	if strings.HasPrefix(rule.ResourceID, dbauthz.ResourcePrefix) {
		rule.OwnerApp = target
	} else {
		rule.ResourceID = resourceIDForApp(target)
	}
	// A paused channel must not switch the copy off for good.
	rule.Enabled = rule.OwnEnabled
	// A channel rule reads back with the channel's target filled in: never store it on the rule.
	if rule.ChannelID != "" {
		rule.NotifyURL, rule.NotifyKind = "", ""
	}
	rule.Labels = maps.Clone(rule.Labels)
	delete(rule.Labels, "disabled_reason")
	rule.PendingSince, rule.FiringSince, rule.LastEvaluatedAt, rule.LastValue, rule.Firing = nil, nil, nil, nil, false
	return rt.alertRules.SaveRule(ctx, rule)
}
