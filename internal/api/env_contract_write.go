package api

import (
	"context"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/envcontract"
	"github.com/glincker/levelrail/internal/failure"
	"github.com/glincker/levelrail/internal/store"
)

const envContractWarningHeader = "Env-Contract-Warning"

// envContractUnreadableMessage is the 409 text for a caller who may not read the contract.
const envContractUnreadableMessage = "this change would remove or empty a required env key"

type envContractBlockedResource struct {
	Error      string                         `json:"error"`
	Code       string                         `json:"code"`
	Keys       []string                       `json:"keys,omitempty"`
	Violations []envContractViolationResource `json:"violations,omitempty"`
}

// removedRequired lists violations after a write on keys that were satisfied before it.
// A key counts as already broken only when it was missing or empty, so a malformed or
// not-secret value cannot be unset in a second step to slip past the check.
func removedRequired(before, after []envcontract.Violation) []envcontract.Violation {
	was := map[string]bool{}
	for _, v := range before {
		if v.Kind == envcontract.KindMissing || v.Kind == envcontract.KindEmpty {
			was[v.Key] = true
		}
	}
	out := []envcontract.Violation{}
	for _, v := range after {
		if was[v.Key] || (v.Kind != envcontract.KindMissing && v.Kind != envcontract.KindEmpty) {
			continue
		}
		out = append(out, v)
	}
	return out
}

func noEnvContractWarning() {}

// addEnvContractWarningHeader merges keys into the header so a multi-app deploy reports every key once.
func addEnvContractWarningHeader(w http.ResponseWriter, keys []string) {
	have := strings.Split(w.Header().Get(envContractWarningHeader), ",")
	for _, k := range keys {
		if !slices.Contains(have, k) {
			have = append(have, k)
		}
	}
	w.Header().Set(envContractWarningHeader, strings.TrimLeft(strings.Join(have, ","), ","))
}

// envContractCheck evaluates a pending change against the stored contract. Mode and the
// stored contract are read first, so an app without a contract pays no secret-store cost.
func (rt *Router) envContractCheck(ctx context.Context, current, target *store.DesiredService, pending []string) (string, []envcontract.Violation, error) {
	mode := rt.envContractMode(ctx)
	if mode != envcontract.ModeWarn && mode != envcontract.ModeBlock {
		return mode, nil, nil
	}
	rules, err := rt.envContractRules(ctx, current.Name)
	if err != nil || len(rules) == 0 {
		return mode, nil, err
	}
	before, err := rt.envContractEnv(ctx, current)
	if err != nil {
		return mode, nil, err
	}
	after, err := rt.envContractEnvWith(ctx, target, pending)
	if err != nil {
		return mode, nil, err
	}
	return mode, removedRequired(envcontract.Evaluate(rules, before), envcontract.Evaluate(rules, after)), nil
}

func (rt *Router) envContractRules(ctx context.Context, app string) ([]envcontract.Rule, error) {
	st, ok := rt.envContractStore()
	if !ok {
		return nil, nil
	}
	stored, err := st.ListEnvContract(ctx, app)
	if err != nil || len(stored) == 0 {
		return nil, err
	}
	rules := make([]envcontract.Rule, 0, len(stored))
	for _, s := range stored {
		rules = append(rules, envcontract.Rule{Key: s.Key, Required: s.Required, Format: s.Format, Secret: s.Secret})
	}
	return rules, nil
}

// envContractNow evaluates every rule against the env as stored, for a deploy that changes
// no env: unlike envContractCheck it also reports keys that were already broken.
func (rt *Router) envContractNow(ctx context.Context, svc *store.DesiredService) (string, []envcontract.Violation, error) {
	return rt.envContractNowWith(ctx, svc, nil)
}

// envContractNowWith counts the secret names in pending as present, for a deploy that stores them first.
func (rt *Router) envContractNowWith(ctx context.Context, svc *store.DesiredService, pending []string) (string, []envcontract.Violation, error) {
	mode := rt.envContractMode(ctx)
	if mode != envcontract.ModeWarn && mode != envcontract.ModeBlock {
		return mode, nil, nil
	}
	rules, err := rt.envContractRules(ctx, svc.Name)
	if err != nil || len(rules) == 0 {
		return mode, nil, err
	}
	env, err := rt.envContractEnvWith(ctx, svc, pending)
	if err != nil {
		return mode, nil, err
	}
	return mode, envcontract.Evaluate(rules, env), nil
}

// envContractDeployGuard is the pre-deploy gate for operator deploys. Automatic rollbacks and
// reconciler redeploys never call it. record is false when the build pipeline records the warn itself.
func (rt *Router) envContractDeployGuard(w http.ResponseWriter, r *http.Request, svc *store.DesiredService, record bool, pending ...string) (func(), bool) {
	mode, v, err := rt.envContractNowWith(r.Context(), svc, pending)
	return rt.envContractRespond(w, r, false, record, svc.Name, mode, v, err)
}

// envContractDeployGuardAll gates a deploy that touches several apps: the first app that blocks
// answers 409, and in warn mode one header lists the keys of every app.
func (rt *Router) envContractDeployGuardAll(w http.ResponseWriter, r *http.Request, svcs []store.DesiredService) (func(), bool) {
	return rt.envContractDeployGuardAllWith(w, r, svcs, nil)
}

// envContractDeployGuardAllWith also counts, per app name, the secret names the request stores before it deploys.
func (rt *Router) envContractDeployGuardAllWith(w http.ResponseWriter, r *http.Request, svcs []store.DesiredService, pendingBy map[string][]string) (func(), bool) {
	dones := make([]func(), 0, len(svcs))
	for i := range svcs {
		done, ok := rt.envContractDeployGuard(w, r, &svcs[i], true, pendingBy[svcs[i].Name]...)
		if !ok {
			return nil, false
		}
		dones = append(dones, done)
	}
	return func() {
		for _, d := range dones {
			d()
		}
	}, true
}

// envContractDeployRefusal is the deploy gate for a path with no response to write (scheduled
// or approved deploys). A non-empty message means refuse; otherwise call done once the deploy ran.
func (rt *Router) envContractDeployRefusal(ctx context.Context, svc *store.DesiredService, actor string) (string, func()) {
	mode, v, err := rt.envContractNow(ctx, svc)
	switch {
	case err != nil && mode == envcontract.ModeBlock:
		return "env contract check failed", nil
	case err != nil:
		return "", noEnvContractWarning
	case len(v) > 0 && mode == envcontract.ModeBlock:
		return "the env contract blocks this deploy: required env keys are missing or empty", nil
	}
	return "", func() { rt.recordEnvContractWarn(ctx, svc.Name, actor, v) }
}

// envContractBuildRefusal gates a build with no response to write (git webhook, push, replays).
// Only block mode returns an error, carrying key names under the prefix the failure classifier
// keys on. Warn mode returns nil: the pipeline hook records the warn, so recording here would double it.
func (rt *Router) envContractBuildRefusal(ctx context.Context, svc *store.DesiredService, actor string) error {
	mode, v, err := rt.envContractNow(ctx, svc)
	switch {
	case err != nil && mode == envcontract.ModeBlock:
		return &envcontract.LookupError{}
	case err != nil || len(v) == 0 || mode != envcontract.ModeBlock:
		return nil
	}
	rt.recordEnvContractEvent(ctx, svc.Name, actor, "Env contract blocked a build", v)
	return &envcontract.BlockedError{Violations: v}
}

// envContractSkipReason is the no-response variant: a non-empty reason means block mode refuses
// this app. In warn mode it returns the violations, so the caller records them after the write.
func (rt *Router) envContractSkipReason(ctx context.Context, current, target *store.DesiredService) (string, []envcontract.Violation) {
	mode, v, err := rt.envContractCheck(ctx, current, target, nil)
	switch {
	case err != nil && mode == envcontract.ModeBlock:
		return "env contract check failed", nil
	case err != nil:
		return "", nil
	case len(v) > 0 && mode == envcontract.ModeBlock:
		return envContractUnreadableMessage, nil
	case mode == envcontract.ModeWarn:
		return "", v
	}
	return "", nil
}

// envContractRefusal guards a write that has no HTTP request (detached or chat driven). A
// non-empty message means refuse; otherwise call done once the write succeeded.
func (rt *Router) envContractRefusal(ctx context.Context, current, target *store.DesiredService) (string, func()) {
	reason, warn := rt.envContractSkipReason(ctx, current, target)
	if reason != "" {
		return reason, nil
	}
	return "", func() { rt.recordEnvContractWarn(ctx, current.Name, appEventActorSystem, warn) }
}

func (rt *Router) recordEnvContractWarn(ctx context.Context, app, actor string, v []envcontract.Violation) {
	rt.recordEnvContractEvent(ctx, app, actor, "Env contract not met by an env change", v)
}

func (rt *Router) recordEnvContractEvent(ctx context.Context, app, actor, title string, v []envcontract.Violation) {
	s := rt.appEvents()
	if s == nil || len(v) == 0 {
		return
	}
	keys := make([]string, 0, len(v))
	for _, x := range v {
		keys = append(keys, x.Key)
	}
	e := store.AppEvent{AppName: app, Actor: actor, Kind: store.AppEventEnvContract, Keys: keys,
		Title: title, Detail: envcontract.Describe(v)}
	if err := s.AddAppEvent(ctx, e); err != nil {
		rt.logger.Error("api: record app event failed", slog.String("error", err.Error()), slog.String("name", app), slog.String("kind", e.Kind))
	}
}

// Policy: automatic rollbacks (deploywatch, deployurls) stay unguarded on purpose, restoring
// a known state must never be blocked; only operator and chat rollbacks are checked.
// envContractWriteGuardService is the one guard for every write: it compares the app's
// effective env now with the app as it will be stored. pending names secrets about to be stored.
// It answers 409 env_contract_blocked and returns false only in block mode; in warn mode the
// returned func records the event and header, so call it once the write succeeded.
func (rt *Router) envContractWriteGuardService(w http.ResponseWriter, r *http.Request, current, target *store.DesiredService, pending ...string) (func(), bool) {
	return rt.envContractGuard(w, r, false, current, target, pending)
}

// envContractDryRunGuard reports a block like the real write would but never records anything.
func (rt *Router) envContractDryRunGuard(w http.ResponseWriter, r *http.Request, current, target *store.DesiredService, pending ...string) bool {
	_, ok := rt.envContractGuard(w, r, true, current, target, pending)
	return ok
}

func (rt *Router) envContractGuard(w http.ResponseWriter, r *http.Request, report bool, current, target *store.DesiredService, pending []string) (func(), bool) {
	mode, v, err := rt.envContractCheck(r.Context(), current, target, pending)
	return rt.envContractRespond(w, r, report, true, current.Name, mode, v, err)
}

func (rt *Router) envContractRespond(w http.ResponseWriter, r *http.Request, report, record bool, name, mode string, v []envcontract.Violation, err error) (func(), bool) {
	if err != nil {
		if mode == envcontract.ModeBlock {
			rt.internalError(w, "api: env contract write check failed", err, slog.String("name", name))
			return nil, false
		}
		return noEnvContractWarning, true
	}
	if len(v) == 0 {
		return noEnvContractWarning, true
	}
	// Key names are contract content: only a caller who could read the contract sees them.
	canRead := rt.callerHasAbility(r, AbilityRead)
	keys := make([]string, 0, len(v))
	res := make([]envContractViolationResource, 0, len(v))
	for _, x := range v {
		keys = append(keys, x.Key)
		res = append(res, envContractViolationResource{Key: x.Key, Kind: string(x.Kind), Reason: x.Reason})
	}
	if mode == envcontract.ModeBlock {
		body := envContractBlockedResource{Error: envContractUnreadableMessage, Code: failure.CodeEnvContractBlocked}
		if canRead {
			body.Error = "this change would remove or empty required env keys: " + strings.Join(keys, ", ")
			body.Keys, body.Violations = keys, res
		}
		writeJSON(w, http.StatusConflict, body)
		return nil, false
	}
	if report {
		return noEnvContractWarning, true
	}
	return func() {
		if record {
			rt.recordEnvContractWarn(r.Context(), name, rt.eventActor(r), v)
		}
		if canRead {
			addEnvContractWarningHeader(w, keys)
		} else {
			addEnvContractWarningHeader(w, []string{"required-keys-affected"})
		}
	}, true
}

// envContractTarget copies the env homes of svc so a projection never touches the loaded app.
func envContractTarget(svc *store.DesiredService) *store.DesiredService {
	t := *svc
	t.Env = maps.Clone(svc.Env)
	if t.Env == nil {
		t.Env = map[string]string{}
	}
	t.SecretEnv = slices.Clone(svc.SecretEnv)
	t.VaultEnv = maps.Clone(svc.VaultEnv)
	t.DatabaseEnv = maps.Clone(svc.DatabaseEnv)
	return &t
}

func dropSecretEnvRef(refs []store.SecretEnvRef, key string) []store.SecretEnvRef {
	return slices.DeleteFunc(refs, func(x store.SecretEnvRef) bool { return x.Name == key })
}

// projectEnvPlan applies an env apply plan to a copy of the app and returns it with the
// secret names the plan is about to store.
func projectEnvPlan(svc *store.DesiredService, req envApplyRequest) (*store.DesiredService, []string) {
	t := envContractTarget(svc)
	var pending []string
	for k, v := range req.Set {
		t.Env[k] = v
	}
	for _, k := range req.Unset {
		delete(t.Env, k)
	}
	for _, k := range req.SecretDelete {
		t.SecretEnv = dropSecretEnvRef(t.SecretEnv, k)
	}
	for _, k := range req.VaultClear {
		delete(t.VaultEnv, k)
	}
	for k := range req.SecretSet {
		pending = append(pending, k)
	}
	for _, k := range req.Convert {
		delete(t.Env, k)
		pending = append(pending, k)
	}
	for k := range req.VaultSet {
		if t.VaultEnv == nil {
			t.VaultEnv = map[string]store.VaultEnvRef{}
		}
		t.VaultEnv[k] = store.VaultEnvRef{}
	}
	return t, pending
}
