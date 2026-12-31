package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sort"

	"github.com/glincker/levelrail/internal/envrules"
	"github.com/glincker/levelrail/internal/secretsource"
	"github.com/glincker/levelrail/internal/store"
)

// envApplyStore is the transactional env writer; *store.DB satisfies it.
type envApplyStore interface {
	ApplyEnvPlan(ctx context.Context, name string, plan store.EnvPlan) (store.EnvApplyResult, error)
	EnvVersion(ctx context.Context, name string) (int, error)
}

// envValueSealer encrypts a value for one slot without saving it.
type envValueSealer interface {
	SealValue(ctx context.Context, serviceName, envKey, plaintext string) ([]byte, error)
}

// envApplyResource carries names and the version only, never a value.
type envApplyResource struct {
	App        string                `json:"app"`
	DryRun     bool                  `json:"dry_run"`
	Changed    bool                  `json:"changed"`
	EnvVersion int                   `json:"env_version"`
	Plan       []store.EnvPlanChange `json:"plan"`
	// Warnings are value findings that did not block the plan; they never contain a value.
	Warnings []envrules.Issue `json:"warnings,omitempty"`
}

// Stable codes of the env apply endpoint, listed in docs/agent-plan-before-apply.md.
const (
	EnvApplyCodeVersionConflict = "env_version_conflict"
	EnvApplyCodeLockedSecret    = "env_locked_secret" //nolint:gosec // error code, not a credential
	EnvApplyCodeDualHome        = "env_dual_home"
	EnvApplyCodeRenameBlocked   = "env_rename_blocked"
	EnvApplyCodeKeyIsSecret     = "env_key_is_secret" //nolint:gosec // error code, not a credential
)

// envApplyConflictResource is the 409 body for a stale expected_version.
type envApplyConflictResource struct {
	Error          string   `json:"error"`
	Code           string   `json:"code"`
	CurrentVersion int      `json:"current_version"`
	PlanKeys       []string `json:"plan_keys"`
}

// handleApplyEnvPlan handles POST /api/v1/apps/{name}/env/apply: plain env,
// secrets and vault references change together or not at all.
func (rt *Router) handleApplyEnvPlan(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if rt.refuseIfProtected(w, r, name) {
		return
	}
	// An empty body decodes to an empty plan, which validation answers with the apply-pending hint.
	req, ok := decodeJSON[envApplyRequest](w, r, maxDecodeBodyBytes, decodeAllowEmpty())
	if !ok {
		return
	}
	if msg := validateEnvPlan(req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if len(req.Rename) > 0 && rt.refuseIfProtectedEnvironment(w, r, name, hintRuntimeChangeProtected) {
		return
	}
	if req.touchesSensitive() && !rt.callerHasAbility(r, AbilityWriteSensitive) {
		writeError(w, http.StatusForbidden, "secret and vault changes need the write:sensitive ability")
		return
	}
	st, ok := rt.apps.(envApplyStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "env apply is not available on this control plane")
		return
	}
	defer lockAppName(name)()
	if len(req.Rename) > 0 && !rt.pinEnvVersion(w, r, st, name, &req) {
		return
	}
	svc, ok := rt.loadRevealApp(w, r, name)
	if !ok {
		return
	}
	carry, ok := rt.expandEnvRenames(w, r, svc, &req)
	if !ok {
		return
	}
	adds := slices.Concat(slices.Collect(maps.Keys(req.Set)), slices.Collect(maps.Keys(req.SecretSet)),
		slices.Collect(maps.Keys(req.VaultSet)), req.Convert, req.SecretDelete, slices.Collect(maps.Keys(req.Rename)))
	if rt.refuseBindMountRun(w, r, svc.BindMounts, slices.ContainsFunc(adds, envrules.RunsCode)) {
		return
	}
	if rt.refuseModelOwned(w, r, name, adds...) {
		return
	}
	if msg := rt.validateEnvPlanRules(r.Context(), svc, req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	plan, ok := rt.buildEnvPlan(w, r, name, withRenamedVaultRefs(svc, req.Rename), req)
	if !ok {
		return
	}
	plan.Rename, plan.Sensitive, plan.RenameSource = req.Rename, carry.sensitive, carry.source
	if req.ExpectedVersion != nil {
		if cur, err := st.EnvVersion(r.Context(), name); err == nil && cur != *req.ExpectedVersion {
			rt.writeEnvApplyError(w, name, req, &store.EnvVersionConflict{Current: cur})
			return
		}
	}
	contractDone := noEnvContractWarning
	target, pending := projectEnvPlan(svc, req)
	if req.DryRun {
		if !rt.envContractDryRunGuard(w, r, svc, target, pending...) {
			return
		}
	} else if contractDone, ok = rt.envContractWriteGuardService(w, r, svc, target, pending...); !ok {
		return
	}
	if !req.DryRun {
		// Before the write, so a failure here can be retried with the same plan.
		if err := rt.forgetComposeVariables(r.Context(), *svc, slices.Concat(req.Convert, slices.Collect(maps.Keys(req.SecretSet)), slices.Collect(maps.Keys(req.VaultSet)))...); err != nil {
			rt.internalError(w, "api: env apply: clear saved compose values failed", err, slog.String("name", name))
			return
		}
	}
	res, err := st.ApplyEnvPlan(r.Context(), name, plan)
	if rt.writeEnvApplyError(w, name, req, err) {
		return
	}
	contractDone()
	out := envApplyResource{App: name, DryRun: req.DryRun, Changed: res.Changed, EnvVersion: res.Version, Plan: res.Changes}
	if out.Plan == nil {
		out.Plan = []store.EnvPlanChange{}
	}
	hosts := rt.appExistingEnv(r.Context(), svc).DatabaseHosts
	for _, set := range []map[string]string{req.Set, req.SecretSet} {
		for _, k := range slices.Sorted(maps.Keys(set)) {
			out.Warnings = append(out.Warnings, envrules.Hints(k, set[k], hosts)...)
		}
	}
	if !req.DryRun && res.Changed {
		rt.afterEnvApply(r, name, req, res)
	}
	writeJSON(w, http.StatusOK, out)
}

// buildEnvPlan validates the plan against policy and seals secret values outside the transaction.
func (rt *Router) buildEnvPlan(w http.ResponseWriter, r *http.Request, name string, svc *store.DesiredService, req envApplyRequest) (store.EnvPlan, bool) {
	plan := store.EnvPlan{
		ExpectedVersion: req.ExpectedVersion, Set: req.Set, Unset: req.Unset, SecretDelete: req.SecretDelete,
		Convert: req.Convert, VaultClear: req.VaultClear, OverwriteLocked: req.OverwriteLocked, DryRun: req.DryRun,
	}
	secretValues := map[string]string{}
	for k, v := range req.SecretSet {
		secretValues[k] = v
	}
	for _, k := range req.Convert {
		v, exists := svc.Env[k]
		if !exists {
			writeError(w, http.StatusNotFound, "no plain variable "+k+" on this app to convert")
			return plan, false
		}
		if v == "" {
			writeError(w, http.StatusBadRequest, "an empty variable cannot become a secret")
			return plan, false
		}
		secretValues[k] = v
	}
	if len(secretValues) > 0 {
		if rt.secrets == nil {
			writeError(w, http.StatusNotImplemented, "secrets are not configured on this control plane (no master key set)")
			return plan, false
		}
		keys := make([]string, 0, len(secretValues))
		values := make([]string, 0, len(secretValues))
		for k, v := range secretValues {
			keys = append(keys, k)
			values = append(values, v)
		}
		sort.Strings(keys)
		if !rt.enforceSecretPolicy(r.Context(), w, svc.EnvironmentID, keys) || !rt.allowProviderRefs(w, r, values...) {
			return plan, false
		}
		sealer, ok := rt.secrets.(envValueSealer)
		if !ok {
			writeError(w, http.StatusNotImplemented, "env apply cannot seal secrets on this control plane")
			return plan, false
		}
		plan.SecretSet = map[string][]byte{}
		for k, v := range secretValues {
			ct, err := sealer.SealValue(r.Context(), name, k, v)
			if err != nil {
				rt.internalError(w, "api: env apply: seal failed", err, slog.String("name", name), slog.String("key", k))
				return plan, false
			}
			plan.SecretSet[k] = ct
		}
	}
	if len(req.VaultSet) > 0 {
		plan.VaultSet = map[string]store.VaultEnvRef{}
		for k, v := range req.VaultSet {
			ref, ok := rt.vaultRefForPlan(w, r, svc, k, v)
			if !ok {
				return plan, false
			}
			plan.VaultSet[k] = ref
		}
	}
	return plan, true
}

func (rt *Router) vaultRefForPlan(w http.ResponseWriter, r *http.Request, svc *store.DesiredService, envVar string, v setAppVaultEnvRequest) (store.VaultEnvRef, bool) {
	if v.Ref != "" {
		parsed, err := secretsource.ParseRef(v.Ref)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid secret reference: "+err.Error())
			return store.VaultEnvRef{}, false
		}
		v = setAppVaultEnvRequest{Conn: parsed.Conn, Path: parsed.Path, Key: parsed.Key, Version: parsed.Version}
	}
	if v.Path == "" || v.Key == "" {
		writeError(w, http.StatusBadRequest, "vault_set entries need a path and a key")
		return store.VaultEnvRef{}, false
	}
	if v.Conn != "" {
		parsed, err := envRefOf(appVaultEnvRef{Conn: v.Conn, Path: v.Path, Key: v.Key, Version: v.Version})
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid secret reference: "+err.Error())
			return store.VaultEnvRef{}, false
		}
		if !rt.allowSecretRefs(w, r, svc.EnvironmentID, parsed) {
			return store.VaultEnvRef{}, false
		}
	}
	if v.Conn == "" && !rt.allowLegacyVaultPath(w, r, svc.VaultEnv[envVar], v.Path) {
		return store.VaultEnvRef{}, false
	}
	return store.VaultEnvRef{Path: v.Path, Key: v.Key, Conn: v.Conn, Version: v.Version}, true
}

// writeEnvApplyError maps a store error to a response and reports whether it wrote one.
func (rt *Router) writeEnvApplyError(w http.ResponseWriter, name string, req envApplyRequest, err error) bool {
	var conflict *store.EnvVersionConflict
	switch {
	case err == nil:
		return false
	case errors.As(err, &conflict):
		writeJSON(w, http.StatusConflict, envApplyConflictResource{
			Error: "the env changed since expected_version; reload and retry", Code: EnvApplyCodeVersionConflict,
			CurrentVersion: conflict.Current, PlanKeys: planKeyNames(req),
		})
	case errors.Is(err, store.ErrServiceNotFound):
		writeError(w, http.StatusNotFound, "app not found")
	case errors.Is(err, store.ErrEnvLockedSecret):
		writeCodedError(w, http.StatusConflict, EnvApplyCodeLockedSecret, "a locked secret is in the plan, set overwrite_locked to confirm replacing it")
	case errors.Is(err, store.ErrEnvDualHome):
		writeCodedError(w, http.StatusConflict, EnvApplyCodeDualHome, "a key in the plan would be both a plain and a secret value; remove one copy first")
	case errors.Is(err, store.ErrEnvKeyIsSecret):
		writeCodedError(w, http.StatusConflict, EnvApplyCodeKeyIsSecret, "a plain key in the plan is stored as a secret; remove the secret first")
	case errors.Is(err, store.ErrEnvRenameOverridden):
		writeCodedError(w, http.StatusConflict, EnvApplyCodeRenameBlocked, "this variable has a preview, branch or pull request value under its old name; remove that value first, then rename")
	case errors.Is(err, store.ErrEnvRenameRotating):
		writeCodedError(w, http.StatusConflict, EnvApplyCodeRenameBlocked, "this secret is being rotated or its previous value is still kept; rename it after the rotation and its grace period end")
	case errors.Is(err, store.ErrEnvRenameBrokered):
		writeCodedError(w, http.StatusConflict, EnvApplyCodeRenameBlocked, "a credential broker route uses the old or the new name; change or remove that route first, then rename")
	case errors.Is(err, store.ErrEnvRenameTargetStored):
		writeCodedError(w, http.StatusConflict, EnvApplyCodeRenameBlocked, "a secret value is already stored under the new name; delete it first or pick another name")
	case errors.Is(err, store.ErrEnvRenameSourceChanged):
		writeCodedError(w, http.StatusConflict, EnvApplyCodeRenameBlocked, "this secret changed while it was being renamed; try again")
	default:
		rt.internalError(w, "api: env apply failed", err, slog.String("name", name))
	}
	return true
}

func planKeyNames(req envApplyRequest) []string {
	seen := map[string]bool{}
	add := func(k string) { seen[k] = true }
	for k := range req.Set {
		add(k)
	}
	for k := range req.SecretSet {
		add(k)
	}
	for k := range req.VaultSet {
		add(k)
	}
	for _, l := range [][]string{req.Unset, req.SecretDelete, req.Convert, req.VaultClear} {
		for _, k := range l {
			add(k)
		}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// afterEnvApply records history, the audit row and the reconcile nudge; names only.
func (rt *Router) afterEnvApply(r *http.Request, name string, req envApplyRequest, res store.EnvApplyResult) {
	keys := make([]string, 0, len(res.Changes))
	for _, c := range res.Changes {
		keys = append(keys, c.Key)
	}
	_, _, actor, _ := rt.currentActor(r)
	if len(req.Set) > 0 || len(req.Unset) > 0 || len(req.Convert) > 0 {
		if svc, err := rt.apps.GetDesiredService(r.Context(), name); err == nil {
			rt.snapshotEnvRevision(r.Context(), name, actor, svc.Env)
		}
	}
	kind := store.AppEventEnvChange
	if len(req.SecretSet) > 0 || len(req.SecretDelete) > 0 || len(req.Convert) > 0 {
		kind = store.AppEventSecretChange
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: kind, Keys: keys, Title: envApplyTitle(req)})
	fields := map[string]any{"app": name, "version": res.Version, "plan": res.Changes}
	if len(req.Rename) > 0 {
		fields["renamed"] = req.Rename
	}
	detail, _ := json.Marshal(fields)
	a := rt.accessActor(r)
	rt.saveAppExpiryAudit(r.Context(), store.AuditEntry{
		ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityWrite, Method: http.MethodPost, Path: "/api/v1/apps/" + name + "/env/apply",
		StatusCode: http.StatusOK, RemoteAddr: clientIP(r), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action: "app.env.apply", Detail: string(detail),
	})
	rt.nudgeReconciler()
}

// envVersionOf reads the app's env version, or 0 when the store keeps none.
func (rt *Router) envVersionOf(ctx context.Context, name string) int {
	st, ok := rt.apps.(envApplyStore)
	if !ok {
		return 0
	}
	v, err := st.EnvVersion(ctx, name)
	if err != nil {
		return 0
	}
	return v
}
