package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/envcontract"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

const (
	secretReuseCodeBlocked = "secret_reuse_blocked" //nolint:gosec // G101: an error code, audit action or plan purpose, not a credential
	secretReuseCodeNewApps = "secret_reuse_new_apps"

	auditActionSecretShared = "secret.reuse_share" //nolint:gosec // G101: an error code, audit action or plan purpose, not a credential
	auditActionSecretMoved  = "secret.reuse_move"  //nolint:gosec // G101: an error code, audit action or plan purpose, not a credential
	auditActionSecretUnused = "secret.reuse_undo"  //nolint:gosec // G101: an error code, audit action or plan purpose, not a credential

	secretSharePlanPurpose = "secret-reuse-share-v1" //nolint:gosec // G101: an error code, audit action or plan purpose, not a credential
	secretReuseUndoTimeout = 10 * time.Second
)

// secretReuseHash binds a confirmation to the plan and the value behind it. It is keyed, so it
// cannot be used to test a guess of the value.
func (rt *Router) secretReuseHash(purpose, value string, plan any) string {
	// ref: eb09b2649b05
	body, _ := json.Marshal(struct {
		Value string
		Plan  any
	}{value, plan})
	m := hmac.New(sha256.New, rt.sec.alertKey)
	m.Write([]byte(purpose + "\x00"))
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}

// selectReuseRows leaves out the rows of apps that were not asked for. It refuses an app that is not in the plan.
func selectReuseRows(w http.ResponseWriter, rows []apiclient.SecretReuseRow, apps []string) bool {
	if len(apps) == 0 {
		return true
	}
	for _, app := range apps {
		if !slices.ContainsFunc(rows, func(row apiclient.SecretReuseRow) bool { return row.App == app }) {
			writeError(w, http.StatusBadRequest, "one of the named apps does not hold this secret")
			return false
		}
	}
	for i := range rows {
		if rows[i].Status == secretReusePlanned && !slices.Contains(apps, rows[i].App) {
			rows[i].Status, rows[i].Reason = secretReuseKept, reuseReasonNotSelected
		}
	}
	return true
}

// handleShareReusedSecret handles POST /api/v1/secrets/reuse/share. It plans unless dry_run is
// false, and then applies only the plan the hash names.
func (rt *Router) handleShareReusedSecret(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[apiclient.SecretReuseShareRequest](w, r, maxDecodeBodyBytes)
	if !ok {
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
	if !slices.Contains(p.targets(), req.To) {
		writeError(w, http.StatusBadRequest, "to must be the project of these apps or one of its own environments")
		return
	}
	copies := p.members(group)
	key, ok := shareableReuseKey(w, copies, req.Key)
	if !ok {
		return
	}
	plan, err := rt.planSecretShare(r.Context(), call, p, copies, req.To, key)
	if err != nil {
		rt.internalError(w, "api: secret reuse: plan failed", err)
		return
	}
	if !selectReuseRows(w, plan.place.Rows, req.Apps) {
		return
	}
	if plannedRows(plan.place.Rows) == 0 {
		plan.block(reuseReasonNothing)
	}
	out := apiclient.SecretReuseShareResult{
		Group: req.Group, DryRun: req.DryRun == nil || *req.DryRun,
		PlanHash: rt.secretReuseHash(secretSharePlanPurpose, plan.value, plan.place),
	}
	if !out.DryRun {
		switch {
		case req.PlanHash != out.PlanHash:
			writeCodedError(w, http.StatusConflict, secretReuseCodePlanChanged, "the plan changed since it was shown; review it again")
			return
		case plan.place.Blocked != "":
			writeCodedError(w, http.StatusConflict, secretReuseCodeBlocked, "this secret cannot be shared here: "+plan.place.Blocked)
			return
		case len(plan.place.NewApps) > 0 && !req.AllowNewApps:
			writeCodedError(w, http.StatusConflict, secretReuseCodeNewApps, "apps without this secret would receive it; confirm them with allow_new_apps")
			return
		}
		if !rt.applySecretShare(w, r, call, p, plan) {
			return
		}
	}
	out.Place = plan.place
	writeJSON(w, http.StatusOK, out)
}

// shareableReuseKey picks the name to share. Copies under other names keep their own value.
func shareableReuseKey(w http.ResponseWriter, copies []reuseCopy, asked string) (string, bool) {
	var keys []string
	for _, c := range copies {
		if !slices.Contains(keys, c.key) {
			keys = append(keys, c.key)
		}
	}
	switch {
	case asked != "" && slices.Contains(keys, asked):
		return asked, true
	case asked == "" && len(keys) == 1:
		return keys[0], true
	case asked == "":
		writeError(w, http.StatusBadRequest, "this value has several names; say which one to share with key")
	default:
		writeError(w, http.StatusBadRequest, "no app in this group has that key")
	}
	return "", false
}

// applySecretShare stores the shared secret, proves it, and only then takes the copies away one by
// one. A copy that cannot be proven equal at that moment stays, and a second run picks it up.
func (rt *Router) applySecretShare(w http.ResponseWriter, r *http.Request, call *secretReuseCall, p *reuseProject, plan *reuseSharePlan) bool {
	ctx := r.Context()
	place := &plan.place
	target := apiclient.SecretReuseTarget{Kind: place.Kind, ID: place.ID}
	scope, _, _ := rt.reuseScope(target)
	fail := func(msg string, err error) bool {
		rt.internalError(w, "api: secret reuse: "+msg, err, slog.String("scope", place.Kind), slog.String("id", place.ID), slog.String("key", place.Key))
		return false
	}
	var created []byte
	if !place.Exists {
		// Released before the copies move: that takes app name locks.
		release := rt.holdRunKeys(r, []string{place.Key})
		defer release()
		if rt.refuseSharedRunKeys(w, r, place.Kind, place.ID, []string{place.Key}) {
			return false
		}
		if !rt.checkSharedSecretEnv(ctx, w, scope, place.ID, place.Key, plan.value) {
			return false
		}
		sealer, ok := rt.secrets.(envValueSealer)
		if !ok {
			writeError(w, http.StatusNotImplemented, "this control plane cannot seal shared secrets")
			return false
		}
		sealed, err := sealer.SealValue(ctx, scope.namespace(place.ID), place.Key, plan.value)
		if err != nil {
			return fail("seal failed", err)
		}
		sharedEnvWriteMu.Lock()
		err = call.st.CreateSharedSecret(ctx, place.Kind, place.ID, place.Key, sealed)
		sharedEnvWriteMu.Unlock()
		release()
		if errors.Is(err, store.ErrSharedKeyTaken) {
			writeCodedError(w, http.StatusConflict, secretReuseCodePlanChanged, "the plan changed since it was shown; review it again")
			return false
		}
		if err != nil {
			return fail("create failed", err)
		}
		created = sealed
		rt.saveAppExpiryAudit(context.WithoutCancel(ctx), rt.secretReuseAudit(r, call, auditActionSecretShared, sharedSecretAuditPath(target, place.Key),
			map[string]any{"scope": place.Kind, "id": place.ID, "key": place.Key, "new_apps": place.NewApps}))
	}
	proven, err := rt.sharedValueIs(ctx, scope, place.ID, place.Key, plan.value)
	if err != nil {
		rt.logger.Error("api: secret reuse: shared secret not proven", slog.String("id", place.ID), slog.String("key", place.Key), slog.String("error", err.Error()))
	}
	// A failed row may still have moved, so it keeps the shared secret too.
	inUse := false
	for i := range place.Rows {
		row := &place.Rows[i]
		if row.Status != secretReusePlanned {
			continue
		}
		if err != nil || !proven {
			row.Status, row.Reason = secretReuseKept, reuseReasonNotProven
			continue
		}
		row.Status, row.Reason = rt.moveReuseCopy(r, call, scope, target, plan.moves[i])
		inUse = inUse || row.Status == secretReuseMoved || row.Status == secretReuseFailed
	}
	switch {
	case created == nil:
	case !inUse:
		place.Exists = !rt.undoSharedSecret(r, call, plan, created)
	default:
		place.Exists = true
	}
	if place.Exists && err == nil && proven {
		rt.noteSharedInCopies(r, p, plan)
	}
	if created != nil && place.Exists {
		// Only apps that newly receive the secret have something to restart for.
		if marker, ok := rt.apps.(envDirtyMarker); ok {
			if err := marker.MarkServicesEnvDirty(context.WithoutCancel(ctx), place.NewApps); err != nil {
				rt.logger.Error("api: secret reuse: mark new apps failed", slog.String("project", p.id), slog.String("error", err.Error()))
			}
		}
	}
	return true
}

func sharedSecretAuditPath(t apiclient.SecretReuseTarget, key string) string {
	return "/api/v1/" + t.Kind + "s/" + t.ID + "/env/secrets/" + key
}

// undoSharedSecret takes back a shared secret that no app uses and reports whether it is gone.
// It stays when an app of the plan lost its own copy to another run or person meanwhile.
func (rt *Router) undoSharedSecret(r *http.Request, call *secretReuseCall, plan *reuseSharePlan, sealed []byte) bool {
	t, key := apiclient.SecretReuseTarget{Kind: plan.place.Kind, ID: plan.place.ID}, plan.place.Key
	holders := make([]string, 0, len(plan.moves))
	for _, c := range plan.moves {
		holders = append(holders, c.svc.Name)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), secretReuseUndoTimeout)
	defer cancel()
	sharedEnvWriteMu.Lock()
	err := call.st.DropSharedSecret(ctx, t.Kind, t.ID, key, sealed, holders)
	sharedEnvWriteMu.Unlock()
	if err != nil {
		rt.logger.Error("api: secret reuse: unused shared secret not removed", slog.String("scope", t.Kind), slog.String("id", t.ID), slog.String("key", key), slog.String("error", err.Error()))
		return false
	}
	rt.saveAppExpiryAudit(ctx, rt.secretReuseAudit(r, call, auditActionSecretUnused, sharedSecretAuditPath(t, key), map[string]any{"scope": t.Kind, "id": t.ID, "key": key}))
	return true
}

// freshReuseCaller resolves the caller again, past the answers cached for this request.
func (rt *Router) freshReuseCaller(r *http.Request, svc store.DesiredService) (*refCaller, bool, error) {
	fresh := r.WithContext(authMemoBypass(withoutProjectAccessMemo(r.Context())))
	if live, err := rt.callerTokenLive(fresh); err != nil || !live {
		return nil, false, err
	}
	c, err := rt.newRefCaller(fresh)
	if err != nil {
		return nil, false, err
	}
	ok, err := rt.mayCompareSecrets(r.Context(), c, svc)
	return c, ok, err
}

// callerTokenLive repeats the token checks of the request gate: a run can outlive a revoked or expired token.
func (rt *Router) callerTokenLive(r *http.Request) (bool, error) {
	var rec *store.APIToken
	var err error
	if token, ok := bearerToken(r); ok {
		rec, err = rt.lookupBearerToken(r.Context(), token)
	} else {
		rec, err = rt.callerTokenRecord(r)
	}
	if errors.Is(err, store.ErrAPITokenNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load caller token: %w", err)
	}
	if rec == nil {
		return true, nil
	}
	if rec.RevokedAt != nil || (rec.ExpiresAt != nil && !rec.ExpiresAt.After(time.Now())) {
		return false, nil
	}
	gone, err := rt.tokenOwnerGone(r.Context(), rec)
	return !gone, err
}

// moveReuseCopy removes one app's copy under its lock, after every check ran again.
func (rt *Router) moveReuseCopy(r *http.Request, call *secretReuseCall, scope sharedEnvSecretScope, t apiclient.SecretReuseTarget, c reuseCopy) (status, reason string) {
	ctx, app := r.Context(), c.svc.Name
	defer lockAppName(app)()
	failed := func(err error) (string, string) {
		rt.logger.Error("api: secret reuse: copy kept", slog.String("name", app), slog.String("key", c.key), slog.String("error", err.Error()))
		return secretReuseFailed, reuseReasonError
	}
	caller, ok, err := rt.freshReuseCaller(r, c.svc)
	if err != nil {
		return failed(err)
	}
	if ok {
		_, ref, _ := rt.reuseScope(t)
		if ok, err = rt.refAllowed(ctx, caller, AbilityWriteSensitive, ref); err != nil {
			return failed(err)
		}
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
	if svc.ProjectID != c.svc.ProjectID || svc.EnvironmentID != c.svc.EnvironmentID {
		return secretReuseKept, reuseReasonChanged
	}
	reason, err = rt.secretShareBlocked(ctx, call.st, caller, *svc, t, c.key, c.value)
	if err != nil {
		return failed(err)
	}
	if reason != "" {
		return secretReuseKept, reason
	}
	// The sealed values are read first: the store refuses the move when either one is replaced later.
	if err := secrets.AppNamespace(app); err != nil {
		return failed(err)
	}
	own, err := call.st.GetSecretValue(ctx, app, c.key)
	if err != nil {
		return failed(err)
	}
	shared, err := call.st.GetSecretValue(ctx, scope.namespace(t.ID), c.key)
	if err != nil {
		return failed(err)
	}
	current, err := rt.secrets.Resolve(ctx, app, c.key)
	if err != nil {
		return failed(err)
	}
	same, err := rt.sharedValueIs(ctx, scope, t.ID, c.key, c.value)
	if err != nil {
		return failed(err)
	}
	if !same || !hmac.Equal([]byte(current), []byte(c.value)) {
		return secretReuseKept, reuseReasonChanged
	}
	next := envContractTarget(svc)
	next.SecretEnv = dropSecretEnvRef(next.SecretEnv, c.key)
	mode, broken, err := rt.envContractCheck(ctx, svc, next, nil)
	if err != nil {
		return failed(err)
	}
	if mode == envcontract.ModeBlock && len(broken) > 0 {
		return secretReuseKept, reuseReasonContract
	}
	_, protected, err := rt.protectedEnvironmentOf(ctx, app)
	if err != nil {
		return failed(err)
	}
	released := &releasedCopyMove{tier: t.Kind, key: c.key, value: c.value}
	err = rt.moveWithReleased(ctx, app, released, protected, func(from, to []byte) error {
		return call.st.MoveSecretToShared(ctx, store.SecretShareMove{
			App: app, Key: c.key, Source: own, SharedSource: shared, Kind: t.Kind, ScopeID: t.ID,
			ProjectID: svc.ProjectID, EnvironmentID: svc.EnvironmentID,
			ValueHash: store.HashEnvValue(app, c.key, c.value), LiveRelease: desiredRelease(*svc), Protected: protected,
			ReleasedFrom: from, ReleasedTo: to,
		})
	})
	var blocked *store.SecretShareBlockedError
	switch {
	case errors.As(err, &blocked):
		return secretReuseKept, blocked.Reason
	case errors.Is(err, store.ErrSecretShareChanged), errors.Is(err, store.ErrReleasedSettingsChanged):
		return secretReuseKept, reuseReasonChanged
	case errors.Is(err, store.ErrReleasedSettingsUnreadable):
		rt.logger.Error("api: secret reuse: released settings unreadable, copy kept", slog.String("name", app), slog.String("key", c.key), slog.String("error", err.Error()))
		return secretReuseKept, reuseReasonError
	case err != nil:
		return failed(err)
	}
	rt.saveAppExpiryAudit(context.WithoutCancel(ctx), rt.secretReuseAudit(r, call, auditActionSecretMoved, "/api/v1/apps/"+app+"/secrets/"+c.key,
		map[string]any{"app": app, "key": c.key, "scope": t.Kind, "id": t.ID}))
	// Not a secret change: the running value stays, so nothing may read this as waiting for a restart.
	rt.recordAppEvent(r, store.AppEvent{AppName: app, Kind: store.AppEventConfigChange, Keys: []string{c.key}, Title: "Now uses the shared secret: " + c.key})
	return secretReuseMoved, ""
}
