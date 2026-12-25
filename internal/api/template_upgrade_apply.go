package api

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/templateupgrade"
)

// Template upgrade knobs, all read from the environment.
const (
	envTemplateUpgradeBackupRequired = "APP_TEMPLATE_UPGRADE_BACKUP_REQUIRED"
	envTemplateUpgradeBackupMaxAge   = "APP_TEMPLATE_UPGRADE_BACKUP_MAX_AGE"
	envTemplateUpgradeCheckInterval  = "APP_TEMPLATE_UPGRADE_CHECK_INTERVAL"
	envTemplateUpgradePoll           = "APP_TEMPLATE_UPGRADE_WATCH_INTERVAL"
	envTemplateUpgradeTimeout        = "APP_TEMPLATE_UPGRADE_WATCH_TIMEOUT"
	envTemplateUpgradeStableFor      = "APP_TEMPLATE_UPGRADE_STABLE_FOR"
	envTemplateUpgradeFailPolls      = "APP_TEMPLATE_UPGRADE_FAIL_POLLS"
)

// Run states of an upgrade.
const (
	upgradeStateWatching       = store.TemplateUpgradeStateWatching
	upgradeStateSucceeded      = "succeeded"
	upgradeStateRolledBack     = "rolled_back"
	upgradeStateRefused        = "refused"
	upgradeStateRollbackFailed = "rollback_failed"
	upgradeStateInterrupted    = store.TemplateUpgradeStateInterrupted
)

// Codes on a refused apply.
const (
	codeUpgradeBlocked      = "upgrade_blocked"
	codeUpgradeUpToDate     = "upgrade_up_to_date"
	codeUpgradeRiskAck      = "upgrade_risk_unacknowledged"
	codeUpgradeCapsAck      = "upgrade_capabilities_unacknowledged"
	codeUpgradeBackup       = "upgrade_backup_required"
	codeUpgradeInProgress   = "upgrade_in_progress"
	codeUpgradeUserServices = "upgrade_user_services"
)

type templateUpgradeSettings struct {
	backupRequired bool
	backupMaxAge   time.Duration
	recheck        time.Duration
	poll           time.Duration
	timeout        time.Duration
	stableFor      time.Duration
	failPolls      int
}

func templateUpgradeSettingsFromEnv() templateUpgradeSettings {
	return templateUpgradeSettings{
		backupRequired: envBoolDefault(envTemplateUpgradeBackupRequired, true),
		backupMaxAge:   envDurationOr(envTemplateUpgradeBackupMaxAge, 24*time.Hour),
		recheck:        envDurationOr(envTemplateUpgradeCheckInterval, time.Hour),
		poll:           envDurationOr(envTemplateUpgradePoll, 5*time.Second),
		timeout:        envDurationOr(envTemplateUpgradeTimeout, 10*time.Minute),
		stableFor:      envDurationOr(envTemplateUpgradeStableFor, 30*time.Second),
		failPolls:      envIntDefault(envTemplateUpgradeFailPolls, 6),
	}
}

type templateUpgradeRequest struct {
	// AcceptRisk acknowledges the plan's risk only.
	AcceptRisk bool `json:"accept_risk"`
	// AcceptCapabilities must equal the capabilities the upgrade adds, as "service:CAP".
	AcceptCapabilities []string `json:"accept_capabilities,omitempty"`
	// RestoreData also puts the volumes back when the upgrade is rolled back; needs root.
	RestoreData bool `json:"restore_data,omitempty"`
}

type templateUpgradeRefusal struct {
	Error   string   `json:"error"`
	Code    string   `json:"code"`
	Volumes []string `json:"volumes,omitempty"`
	// Capabilities lists the "service:CAP" an upgrade would add, when they were not accepted.
	Capabilities []string                  `json:"capabilities,omitempty"`
	Plan         *templateupgrade.Plan     `json:"plan,omitempty"`
	Blocks       []templateupgrade.Blocker `json:"blockers,omitempty"`
}

// handleApplyTemplateUpgrade handles POST /api/v1/apps/{name}/template-upgrade:
// re-plans, refuses on blockers or a stale backup, deploys the merged
// template through the normal compose path and watches the outcome.
func (rt *Router) handleApplyTemplateUpgrade(w http.ResponseWriter, r *http.Request) {
	appID := r.PathValue("name")
	var req templateUpgradeRequest
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if !rt.deployGateWithHint(w, r, appID, hintTemplateUpgradeProtected) {
		return
	}
	st, e := rt.loadTemplateUpgrade(r, appID)
	if e != nil {
		rt.writeTemplateUpgradeErr(w, appID, e)
		return
	}
	cfg := templateUpgradeSettingsFromEnv()
	plan := st.plan
	switch {
	case !plan.HasChanges:
		writeJSON(w, http.StatusConflict, templateUpgradeRefusal{Error: "the app already matches the template", Code: codeUpgradeUpToDate})
		return
	case len(plan.Blockers) > 0:
		writeJSON(w, http.StatusConflict, templateUpgradeRefusal{Error: "the upgrade has blockers that need manual steps", Code: codeUpgradeBlocked, Blocks: plan.Blockers, Plan: &plan})
		return
	case !plan.Automatic && !req.AcceptRisk:
		writeJSON(w, http.StatusConflict, templateUpgradeRefusal{Error: "the upgrade is high risk and needs accept_risk", Code: codeUpgradeRiskAck, Plan: &plan})
		return
	}
	if !rt.templateUpgradeGate(w, r, st) {
		return
	}
	if req.RestoreData && (rt.serviceVolumeRestoreRunner == nil || !rt.callerIsRoot(r)) {
		writeError(w, http.StatusForbidden, "restore_data overwrites volume data and needs root access and configured restores")
		return
	}
	merged, err := templateupgrade.Merge(st.latest.Compose, st.tpl, plan)
	if errors.Is(err, templateupgrade.ErrUserServices) {
		writeJSON(w, http.StatusConflict, templateUpgradeRefusal{Error: err.Error(), Code: codeUpgradeUserServices})
		return
	}
	if err != nil {
		rt.internalError(w, "api: template upgrade: merge failed", err, slog.String("app", appID))
		return
	}
	grants, ok := rt.templateCapGrants(w, r, st.latest.TemplateID)
	if !ok {
		return
	}
	accepted := normalizeAcceptedCaps(req.AcceptCapabilities)
	var added []string
	capGate := func(want []string) bool {
		if slices.Equal(want, accepted) {
			return true
		}
		msg := "the upgrade adds capabilities and needs accept_capabilities to list exactly them"
		if len(want) == 0 {
			msg = "accept_capabilities lists capabilities the upgrade does not add"
		}
		writeJSON(w, http.StatusConflict, templateUpgradeRefusal{Error: msg, Code: codeUpgradeCapsAck, Capabilities: want, Plan: &plan})
		return false
	}
	run := templateUpgradeRun{AppID: appID, State: upgradeStateWatching, FromRevision: st.latest.Revision, StartedAt: time.Now().UTC().Format(time.RFC3339)}
	if !rt.templateUpgrades.start(r.Context(), run) {
		writeJSON(w, http.StatusConflict, templateUpgradeRefusal{Error: "an upgrade of this app is already running", Code: codeUpgradeInProgress})
		return
	}
	refused := func(msg string) {
		rt.templateUpgrades.update(appID, func(cur *templateUpgradeRun) {
			cur.State, cur.Message, cur.FinishedAt = upgradeStateRefused, msg, time.Now().UTC().Format(time.RFC3339)
		})
	}
	snapshots, ok := rt.takeUpgradeSnapshot(w, r, appID, cfg, req.RestoreData)
	if !ok {
		refused("no snapshot, nothing changed")
		return
	}
	resp, ok := rt.lockedComposeDeploy(w, r, appID, []byte(merged), composeDeployOpts{
		profiles: st.latest.Profiles, source: store.ComposeRevisionSourceTemplate, templateID: st.latest.TemplateID, capGrants: grants,
		capGate: capGate, addedCaps: &added,
	})
	if !ok {
		refused("the deploy was refused, nothing changed")
		return
	}
	rt.auditAddedCapabilities(r, appID, st.latest.TemplateID, "template_upgrade", added)
	rt.templateUpgrades.update(appID, func(cur *templateUpgradeRun) { cur.ToRevision = resp.Revision })
	bg := r.Clone(context.WithoutCancel(r.Context()))
	if !req.RestoreData {
		snapshots = nil
	}
	go rt.watchTemplateUpgrade(bg, st, cfg, snapshots)
	cur, _ := rt.templateUpgrades.get(appID)
	writeJSON(w, http.StatusAccepted, cur)
}

// volumesWithoutFreshBackup lists "service/volume" for every named volume of
// the app that lacks a successful backup newer than maxAge.
func (rt *Router) volumesWithoutFreshBackup(ctx context.Context, appID string, maxAge time.Duration) ([]string, error) {
	services, err := rt.appGroups.ListServicesByApp(ctx, appID)
	if err != nil {
		return nil, err
	}
	var stale []string
	cutoff := time.Now().Add(-maxAge)
	for _, svc := range services {
		for _, v := range svc.Volumes {
			logical, owned := ownedVolume(svc, v)
			if !owned {
				continue
			}
			hist, err := rt.serviceVolumeBackupHistory.ListServiceVolumeBackupHistory(ctx, svc.Name, logical, 10, nil)
			if err != nil {
				return nil, err
			}
			if !hasFreshBackup(hist, cutoff) {
				stale = append(stale, svc.Name+"/"+logical)
			}
		}
	}
	sort.Strings(stale)
	return stale, nil
}

func hasFreshBackup(hist []store.BackupHistory, cutoff time.Time) bool {
	for _, h := range hist {
		if h.Status != store.BackupStatusSucceeded {
			continue
		}
		if t, err := time.Parse(time.RFC3339, h.FinishedAt); err == nil && t.After(cutoff) {
			return true
		}
	}
	return false
}

// watchTemplateUpgrade follows the new revision until it is stable, failed
// or timed out; any failure re-applies the revision that was running before.
func (rt *Router) watchTemplateUpgrade(r *http.Request, st templateUpgradeState, cfg templateUpgradeSettings, restore []store.PredeploySnapshot) {
	appID := st.plan.AppID
	started, _ := rt.templateUpgrades.get(appID)
	since, _ := time.Parse(time.RFC3339, started.StartedAt)
	ctx, cancel := context.WithTimeout(r.Context(), cfg.timeout)
	defer cancel()

	reason := rt.waitForUpgradeOutcome(ctx, appID, since, cfg)
	if reason == "" {
		rt.templateUpgrades.update(appID, func(cur *templateUpgradeRun) {
			cur.State, cur.FinishedAt = upgradeStateSucceeded, time.Now().UTC().Format(time.RFC3339)
		})
		rt.logger.Info("api: template upgrade succeeded", slog.String("app", appID))
		return
	}
	rt.logger.Warn("api: template upgrade failed, rolling back", slog.String("app", appID), slog.String("reason", reason))
	rb := &captureWriter{header: http.Header{}}
	// The caller's session may be revoked by now; the rollback restores a known good revision, so it runs as the system.
	r = r.WithContext(withSystemDeploy(r.Context()))
	resp, rolledAdded, ok := rt.rollbackTemplateUpgrade(rb, r, st, started.ToRevision)
	if ok {
		rt.auditAddedCapabilities(r, appID, st.latest.TemplateID, "template_upgrade_auto_rollback", rolledAdded)
	}
	var restoreErr error
	if ok && len(restore) > 0 {
		if restoreErr = rt.restoreUpgradeSnapshots(r.Context(), appID, restore); restoreErr == nil {
			reason += "; volume data was restored from the snapshot taken before the upgrade"
		}
	}
	rt.templateUpgrades.update(appID, func(cur *templateUpgradeRun) {
		cur.FinishedAt = time.Now().UTC().Format(time.RFC3339)
		if restoreErr != nil {
			cur.State, cur.RollbackRevision, cur.Message = upgradeStateRollbackFailed, resp.Revision, reason+"; the previous version is back but restoring data failed: "+restoreErr.Error()
			return
		}
		if ok {
			cur.State, cur.RollbackRevision, cur.Message = upgradeStateRolledBack, resp.Revision, reason
			return
		}
		cur.State, cur.Message = upgradeStateRollbackFailed, reason+"; rollback was refused: "+rb.body.String()
	})
}

// rollbackTemplateUpgrade re-applies the revision from before the upgrade. The checks, the saved variables
// and the deploy share one lock, so a stack that replaced this one never receives its values.
func (rt *Router) rollbackTemplateUpgrade(w http.ResponseWriter, r *http.Request, st templateUpgradeState, upgraded int) (composeDeployResponse, []string, bool) {
	appID := st.plan.AppID
	mu := composeGitLock(appID)
	mu.Lock()
	defer mu.Unlock()
	same, err := rt.sameUpgradedStack(r.Context(), st.latest, upgraded)
	if err != nil {
		rt.internalError(w, "api: template upgrade: rollback: check stack failed", err, slog.String("app", appID))
		return composeDeployResponse{}, nil, false
	}
	if !same {
		writeError(w, http.StatusConflict, "the stack was replaced or deployed again since the upgrade")
		return composeDeployResponse{}, nil, false
	}
	grants, ok := rt.rollbackCapGrants(w, r, appID, st.latest.TemplateID)
	if !ok {
		return composeDeployResponse{}, nil, false
	}
	variables, err := rt.loadComposeVariables(r.Context(), appID, st.latest.Revision)
	if err != nil {
		rt.internalError(w, "api: template upgrade: rollback: load variables failed", err, slog.String("app", appID))
		return composeDeployResponse{}, nil, false
	}
	var added []string
	resp, ok := rt.deployComposeBody(w, r, appID, []byte(st.latest.Compose), composeDeployOpts{
		profiles: st.latest.Profiles, source: store.ComposeRevisionSourceRollback, templateID: st.latest.TemplateID, variables: variables,
		capGrants: grants, dropUngrantedCaps: st.latest.TemplateID != "", addedCaps: &added, sameStack: true,
	})
	return resp, added, ok
}

// sameUpgradedStack reports whether the upgrade is still the newest deploy of the stack it started from.
// Revision numbers restart with a new stack, so the old revision's time is compared too.
func (rt *Router) sameUpgradedStack(ctx context.Context, from store.ComposeRevision, upgraded int) (bool, error) {
	members, err := rt.appGroups.ListServicesByApp(ctx, from.AppID)
	if err != nil || len(members) == 0 {
		return false, err
	}
	revs := rt.composeRevisionStore()
	if revs == nil {
		return false, nil
	}
	if upgraded == 0 {
		// The upgrade's own history row is best effort.
		upgraded = from.Revision
	}
	for _, want := range []int{0, from.Revision} {
		rev, err := revs.GetComposeRevision(ctx, from.AppID, want)
		if errors.Is(err, store.ErrComposeRevisionNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if want == 0 && rev.Revision != upgraded || want != 0 && !rev.CreatedAt.Equal(from.CreatedAt) {
			return false, nil
		}
	}
	return true, nil
}

// waitForUpgradeOutcome returns "" once the stack is running and stable, or
// the reason it is not: a failed deploy attempt, a crash loop or a timeout.
func (rt *Router) waitForUpgradeOutcome(ctx context.Context, appID string, since time.Time, cfg templateUpgradeSettings) string {
	tick := time.NewTicker(cfg.poll)
	defer tick.Stop()
	var bad int
	var stableSince time.Time
	for {
		select {
		case <-ctx.Done():
			return "the stack did not become ready in time"
		case <-tick.C:
		}
		phase, services, err := rt.stackPhase(ctx, appID)
		if err != nil {
			continue
		}
		if name := rt.failedAttemptSince(ctx, services, since); name != "" {
			return "the deploy of " + name + " failed"
		}
		switch phase {
		case composePhaseRunning:
			bad = 0
			if stableSince.IsZero() {
				stableSince = time.Now()
			}
			if time.Since(stableSince) >= cfg.stableFor {
				return ""
			}
		case composePhaseFailed, composePhaseDegraded:
			stableSince = time.Time{}
			bad++
			if bad >= cfg.failPolls {
				return "the stack is crash looping or unhealthy"
			}
		default:
			stableSince, bad = time.Time{}, 0
		}
	}
}

func (rt *Router) stackPhase(ctx context.Context, appID string) (string, []store.DesiredService, error) {
	services, err := rt.appGroups.ListServicesByApp(ctx, appID)
	if err != nil {
		return "", nil, err
	}
	names := make([]string, len(services))
	for i, s := range services {
		names[i] = applicationControllerName(s.Name)
	}
	conds, err := rt.deploys.GetConditionsForControllers(ctx, names)
	if err != nil {
		return "", nil, err
	}
	views := make([]composeServiceStatus, 0, len(services))
	for _, s := range services {
		views = append(views, composeServiceView(appID, s, conds[applicationControllerName(s.Name)]))
	}
	return composeStackPhase(views), services, nil
}

func (rt *Router) failedAttemptSince(ctx context.Context, services []store.DesiredService, since time.Time) string {
	if rt.deployAttempts == nil {
		return ""
	}
	for _, s := range services {
		list, err := rt.deployAttempts.ListDeployAttempts(ctx, s.Name)
		if err != nil || len(list) == 0 {
			continue
		}
		if a := list[0]; a.Status == store.DeployAttemptStatusFailed && !a.StartedAt.Before(since) {
			return s.Name
		}
	}
	return ""
}

// captureWriter lets the rollback reuse the handler-shaped deploy path
// without a live HTTP response.
type captureWriter struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (c *captureWriter) Header() http.Header { return c.header }
func (c *captureWriter) WriteHeader(s int)   { c.status = s }
func (c *captureWriter) Write(b []byte) (int, error) {
	return c.body.Write(b)
}
