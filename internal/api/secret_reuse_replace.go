package api

import (
	"context"
	"crypto/hmac"
	"errors"
	"log/slog"
	"net/http"
	"slices"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/envrules"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

const (
	auditActionSecretReplaced = "secret.reuse_replace"    //nolint:gosec // G101: an error code, audit action or plan purpose, not a credential
	secretReplacePlanPurpose  = "secret-reuse-replace-v1" //nolint:gosec // G101: an error code, audit action or plan purpose, not a credential
)

// secretReplaceBlocked says why svc keeps the old value, or "".
func (rt *Router) secretReplaceBlocked(ctx context.Context, st secretReuseStore, c *refCaller, svc store.DesiredService, key string) (string, error) {
	// ref: 61e1d07e62ac
	allowed, err := rt.reuseAllowed(ctx, c, AbilityWriteSensitive, svc)
	if err != nil {
		return "", err
	}
	// Host directories are root's to hand out, so only root may replace what runs beside them.
	if !allowed || (len(svc.BindMounts) > 0 && envrules.RunsCode(key) && !hasAbility(c.abilities, AbilityRoot)) {
		return reuseReasonAccess, nil
	}
	locked, err := rt.reuseAppLocked(ctx, svc)
	if err != nil {
		return "", err
	}
	if locked {
		return reuseReasonAppLocked, nil
	}
	if mode, _ := rt.secretPolicyMode(ctx, svc.EnvironmentID); mode == runtimesettings.SecretRefModeEnforce {
		return reuseReasonPolicy, nil
	}
	return st.SecretReplaceBlock(ctx, svc.Name, key)
}

// handleReplaceReusedSecret handles POST /api/v1/secrets/reuse/replace: one new value for every copy.
// It restarts nothing, so each app shows the change as waiting, like a single secret edit.
func (rt *Router) handleReplaceReusedSecret(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[apiclient.SecretReuseReplaceRequest](w, r, maxDecodeBodyBytes)
	if !ok {
		return
	}
	dryRun := req.DryRun == nil || *req.DryRun
	if dryRun && req.Value != "" {
		writeError(w, http.StatusBadRequest, "send the value only when you apply the plan")
		return
	}
	if !dryRun && req.Value == "" {
		writeError(w, http.StatusBadRequest, "value is required")
		return
	}
	call, ok := rt.startSecretReuse(w, r, req.StepUp)
	if !ok {
		return
	}
	projects, ok := rt.loadReuseProjects(w, r, call, req.Project)
	if !ok {
		return
	}
	p, group, ok := rt.findReuseGroup(w, r, call, projects, req.Group)
	if !ok {
		return
	}
	copies := p.members(group)
	rows := make([]apiclient.SecretReuseRow, 0, len(copies))
	for _, c := range copies {
		row := apiclient.SecretReuseRow{App: c.svc.Name, Key: c.key, Status: secretReusePlanned}
		reason, err := rt.secretReplaceBlocked(r.Context(), call.st, call.caller, c.svc, c.key)
		if err == nil {
			_, row.NeedsApproval, err = rt.protectedEnvironmentOf(r.Context(), c.svc.Name)
		}
		if err != nil {
			rt.internalError(w, "api: secret reuse: plan replace failed", err, slog.String("name", c.svc.Name))
			return
		}
		if reason != "" {
			row.Status, row.Reason = secretReuseBlocked, reason
		}
		rows = append(rows, row)
	}
	if !selectReuseRows(w, rows, req.Apps) {
		return
	}
	// After the app rows, so rows and copies stay aligned.
	rows = append(rows, p.sharedRows(group)...)
	old := copies[0].value
	out := apiclient.SecretReuseReplaceResult{Group: req.Group, DryRun: dryRun, Rows: rows,
		PlanHash: rt.secretReuseHash(secretReplacePlanPurpose, old, rows)}
	if dryRun {
		writeJSON(w, http.StatusOK, out)
		return
	}
	if req.PlanHash != out.PlanHash {
		writeCodedError(w, http.StatusConflict, secretReuseCodePlanChanged, "the plan changed since it was shown; review it again")
		return
	}
	if plannedRows(rows) == 0 {
		writeCodedError(w, http.StatusConflict, secretReuseCodeBlocked, "none of these copies can be replaced")
		return
	}
	if hmac.Equal([]byte(req.Value), []byte(old)) {
		writeSameSecretValue(w)
		return
	}
	if !rt.checkReuseReplacement(w, r, copies, rows, req.Value) {
		return
	}
	changed := false
	for i := range rows {
		if rows[i].Status != secretReusePlanned {
			continue
		}
		rows[i].Status, rows[i].Reason = rt.replaceReuseCopy(r, call, copies[i], req.Value)
		changed = changed || rows[i].Status == secretReuseReplaced
	}
	if changed {
		rt.nudgeReconciler()
	}
	writeJSON(w, http.StatusOK, out)
}

// checkReuseReplacement holds the new value to the rules of a single secret edit, for every app, before the first write.
func (rt *Router) checkReuseReplacement(w http.ResponseWriter, r *http.Request, copies []reuseCopy, rows []apiclient.SecretReuseRow, value string) bool {
	if !rt.allowProviderRefs(w, r, value) {
		return false
	}
	for i, c := range copies {
		if rows[i].Status != secretReusePlanned {
			continue
		}
		if msg := rt.envRefusal(r.Context(), map[string]string{c.key: value}, existingEnv(&c.svc), envrules.Options{Secret: true, Multiline: true}); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return false
		}
	}
	return true
}

// replaceReuseCopy writes one app's new value under its lock, only while it still holds the compared one.
// The settings of the last release keep the old value: putting the new one there would skip an approval.
func (rt *Router) replaceReuseCopy(r *http.Request, call *secretReuseCall, c reuseCopy, value string) (status, reason string) {
	ctx, app := r.Context(), c.svc.Name
	defer lockAppName(app)()
	failed := func(err error) (string, string) {
		rt.logger.Error("api: secret reuse: replace failed", slog.String("name", app), slog.String("key", c.key), slog.String("error", err.Error()))
		return secretReuseFailed, reuseReasonError
	}
	caller, ok, err := rt.freshReuseCaller(r, c.svc)
	if err != nil {
		return failed(err)
	}
	if !ok {
		return secretReuseKept, reuseReasonAccess
	}
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if errors.Is(err, store.ErrServiceNotFound) {
		return secretReuseKept, reuseReasonChanged
	}
	if err != nil {
		return failed(err)
	}
	if svc.ProjectID != c.svc.ProjectID || svc.EnvironmentID != c.svc.EnvironmentID || !slices.Contains(store.SecretEnvNames(svc.SecretEnv), c.key) {
		return secretReuseKept, reuseReasonChanged
	}
	reason, err = rt.secretReplaceBlocked(ctx, call.st, caller, *svc, c.key)
	if err != nil {
		return failed(err)
	}
	if reason != "" {
		return secretReuseKept, reason
	}
	if err := secrets.AppNamespace(app); err != nil {
		return failed(err)
	}
	source, err := call.st.GetSecretValue(ctx, app, c.key)
	if err != nil {
		return failed(err)
	}
	current, err := rt.secrets.Resolve(ctx, app, c.key)
	if err != nil {
		return failed(err)
	}
	if !hmac.Equal([]byte(current), []byte(c.value)) {
		return secretReuseKept, reuseReasonChanged
	}
	sealer, ok := rt.secrets.(envValueSealer)
	if !ok {
		return failed(errors.New("the secret store cannot seal values"))
	}
	sealed, err := sealer.SealValue(ctx, app, c.key, value)
	if err != nil {
		return failed(err)
	}
	done, err := call.st.ReplaceSecretValueIf(ctx, app, c.key, source, sealed)
	if err != nil {
		return failed(err)
	}
	if !done {
		return secretReuseKept, reuseReasonChanged
	}
	rt.saveAppExpiryAudit(context.WithoutCancel(ctx), rt.secretReuseAudit(r, call, auditActionSecretReplaced, "/api/v1/apps/"+app+"/secrets/"+c.key,
		map[string]any{"app": app, "key": c.key}))
	rt.recordAppEvent(r, store.AppEvent{AppName: app, Kind: store.AppEventSecretChange, Keys: []string{c.key}, Title: "Secret set: " + c.key})
	return secretReuseReplaced, ""
}
