package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/envcontract"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

const maxEnvContractRules = 500

type envContractStore interface {
	ListEnvContract(ctx context.Context, app string) ([]store.EnvContractRule, error)
	ReplaceEnvContract(ctx context.Context, app string, rules []store.EnvContractRule) error
	DeleteAppEnvContract(ctx context.Context, app string) error
}

type envContractRuleResource struct {
	Key      string `json:"key"`
	Required bool   `json:"required"`
	Format   string `json:"format"`
	Secret   bool   `json:"secret"`
	Source   string `json:"source"`
}

type envContractResponse struct {
	Rules []envContractRuleResource `json:"rules"`
	Mode  string                    `json:"mode"`
}

type putEnvContractRequest struct {
	Rules []envContractRuleResource `json:"rules"`
	// Mode is accepted only when it echoes the global setting; the mode is not per app.
	Mode string `json:"mode,omitempty"`
}

type envContractViolationResource struct {
	Key    string `json:"key"`
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
}

// envContractCheckRequest is the optional body of a check: key names a repo
// file says the code reads. Names only, never values.
type envContractCheckRequest struct {
	Keys []envContractWantedKey `json:"keys"`
}

type envContractWantedKey struct {
	Key      string `json:"key"`
	Optional bool   `json:"optional"`
}

type envContractCheckResponse struct {
	Mode       string                         `json:"mode"`
	Violations []envContractViolationResource `json:"violations"`
}

func (rt *Router) envContractStore() (envContractStore, bool) {
	s, ok := rt.apps.(envContractStore)
	return s, ok
}

func (rt *Router) envContractMode(ctx context.Context) string {
	if rt.runtimeSettings == nil {
		return envcontract.ModeWarn
	}
	return rt.runtimeSettings.String(ctx, runtimesettings.KeyEnvContractMode)
}

func envContractRulesToResource(rules []store.EnvContractRule) []envContractRuleResource {
	out := make([]envContractRuleResource, 0, len(rules))
	for _, r := range rules {
		out = append(out, envContractRuleResource{Key: r.Key, Required: r.Required, Format: r.Format, Secret: r.Secret, Source: r.Source})
	}
	return out
}

// handleGetEnvContract handles GET /api/v1/apps/{name}/env/contract.
func (rt *Router) handleGetEnvContract(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if _, ok := rt.loadRevealApp(w, r, name); !ok {
		return
	}
	st, ok := rt.envContractStore()
	if !ok {
		writeError(w, http.StatusNotImplemented, "env contracts are not available on this control plane")
		return
	}
	rules, err := st.ListEnvContract(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: list env contract failed", err, slog.String("name", name))
		return
	}
	writeJSON(w, http.StatusOK, envContractResponse{Rules: envContractRulesToResource(rules), Mode: rt.envContractMode(r.Context())})
}

// handlePutEnvContract handles PUT /api/v1/apps/{name}/env/contract: it replaces the whole contract.
func (rt *Router) handlePutEnvContract(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if rt.refuseIfProtected(w, r, name) {
		return
	}
	var req putEnvContractRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.Mode != "" && req.Mode != rt.envContractMode(r.Context()) {
		writeError(w, http.StatusBadRequest, "the env contract mode is not per app: change the runtime setting env.contract.mode")
		return
	}
	if len(req.Rules) > maxEnvContractRules {
		writeError(w, http.StatusBadRequest, "too many contract rules")
		return
	}
	st, ok := rt.envContractStore()
	if !ok {
		writeError(w, http.StatusNotImplemented, "env contracts are not available on this control plane")
		return
	}
	defer lockAppName(name)()
	if _, ok := rt.loadRevealApp(w, r, name); !ok {
		return
	}
	prev, err := st.ListEnvContract(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: read env contract failed", err, slog.String("name", name))
		return
	}
	prevSource := map[string]string{}
	for _, p := range prev {
		prevSource[p.Key] = p.Source
	}
	rules := make([]store.EnvContractRule, 0, len(req.Rules))
	for _, in := range req.Rules {
		in.Key = strings.TrimSpace(in.Key)
		if !checkEnvKeys(w, []string{in.Key}) {
			return
		}
		if err := envcontract.ValidFormat(in.Format); err != nil {
			writeError(w, http.StatusBadRequest, in.Key+": "+err.Error())
			return
		}
		src := prevSource[in.Key]
		if src == "" {
			src = store.EnvContractSourceManual
		}
		rules = append(rules, store.EnvContractRule{Key: in.Key, Required: in.Required, Format: in.Format, Secret: in.Secret, Source: src})
	}
	if err := st.ReplaceEnvContract(r.Context(), name, rules); err != nil {
		if strings.Contains(err.Error(), store.ErrEnvContractInvalid.Error()) {
			writeError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), store.ErrEnvContractInvalid.Error()+": "))
			return
		}
		rt.internalError(w, "api: save env contract failed", err, slog.String("name", name))
		return
	}
	keys := make([]string, 0, len(rules))
	for _, x := range rules {
		keys = append(keys, x.Key)
	}
	rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: store.AppEventConfigChange, Keys: keys, Title: "Env contract updated"})
	rt.auditEnvContractChange(r, name, keys)
	writeJSON(w, http.StatusOK, envContractResponse{Rules: envContractRulesToResource(rules), Mode: rt.envContractMode(r.Context())})
}

// envContractEnv describes the app's effective env for the evaluator. Secrets
// count only when a stored value exists, and no value leaves this function.
func (rt *Router) envContractEnv(ctx context.Context, svc *store.DesiredService) (envcontract.Env, error) {
	return rt.envContractEnvWith(ctx, svc, nil)
}

// envContractEnvWith is envContractEnv plus secret names a pending write is about to store,
// which count as present without a stored value yet.
func (rt *Router) envContractEnvWith(ctx context.Context, svc *store.DesiredService, pending []string) (envcontract.Env, error) {
	declared := store.SecretEnvNames(svc.SecretEnv)
	if rt.secrets != nil && secrets.AppNamespace(svc.Name) == nil {
		keys, err := rt.secrets.ListKeys(ctx, svc.Name)
		if err != nil {
			return nil, err
		}
		have := map[string]bool{}
		for _, k := range keys {
			have[k.Key] = true
		}
		kept := declared[:0:0]
		for _, n := range declared {
			if have[n] {
				kept = append(kept, n)
			}
		}
		declared = kept
	}
	declared = append(declared, pending...)
	var other []string
	for k, ref := range svc.DatabaseEnv {
		// A dead ref resolves to nothing, so it must not satisfy a required key.
		if ref.Instance == store.DanglingDatabaseInstance {
			continue
		}
		other = append(other, k)
	}
	for k := range svc.VaultEnv {
		other = append(other, k)
	}
	return envcontract.FromParts(svc.Env, declared, other), nil
}

// envContractViolations evaluates the stored contract against the app's current env.
func (rt *Router) envContractViolations(ctx context.Context, svc *store.DesiredService, wanted []envContractWantedKey) ([]envcontract.Violation, error) {
	st, ok := rt.envContractStore()
	if !ok {
		return []envcontract.Violation{}, nil
	}
	stored, err := st.ListEnvContract(ctx, svc.Name)
	if err != nil {
		return nil, err
	}
	rules := make([]envcontract.Rule, 0, len(stored))
	for _, s := range stored {
		rules = append(rules, envcontract.Rule{Key: s.Key, Required: s.Required, Format: s.Format, Secret: s.Secret})
	}
	env, err := rt.envContractEnv(ctx, svc)
	if err != nil {
		return nil, err
	}
	return envcontract.Evaluate(withWantedKeys(rules, wanted), env), nil
}

// withWantedKeys adds a required rule for each file-declared key the stored contract does not already cover.
func withWantedKeys(rules []envcontract.Rule, wanted []envContractWantedKey) []envcontract.Rule {
	have := map[string]bool{}
	for _, r := range rules {
		have[r.Key] = true
	}
	for _, w := range wanted {
		if w.Optional || have[w.Key] {
			continue
		}
		have[w.Key] = true
		rules = append(rules, envcontract.Rule{Key: w.Key, Required: true})
	}
	return rules
}

// handleCheckEnvContract handles POST /api/v1/apps/{name}/env/contract/check: a dry check that changes nothing.
func (rt *Router) handleCheckEnvContract(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	svc, ok := rt.loadRevealApp(w, r, name)
	if !ok {
		return
	}
	var req envContractCheckRequest
	if r.ContentLength != 0 {
		if !decodeReq(w, r, &req) {
			return
		}
	}
	if len(req.Keys) > maxEnvContractRules {
		writeError(w, http.StatusBadRequest, "too many keys to check")
		return
	}
	for i := range req.Keys {
		req.Keys[i].Key = strings.TrimSpace(req.Keys[i].Key)
		if !checkEnvKeys(w, []string{req.Keys[i].Key}) {
			return
		}
	}
	v, err := rt.envContractViolations(r.Context(), svc, req.Keys)
	if err != nil {
		rt.internalError(w, "api: env contract check failed", err, slog.String("name", name))
		return
	}
	if !rt.callerHasAbility(r, AbilityReadSensitive) {
		v = redactEnvContractViolations(v, req.Keys)
	}
	out := envContractCheckResponse{Mode: rt.envContractMode(r.Context()), Violations: make([]envContractViolationResource, 0, len(v))}
	for _, x := range v {
		out.Violations = append(out.Violations, envContractViolationResource{Key: x.Key, Kind: string(x.Kind), Reason: x.Reason})
	}
	writeJSON(w, http.StatusOK, out)
}

// redactEnvContractViolations is what a caller without read:sensitive may see:
// only set or empty results, and key names only for keys the caller supplied.
// Shape checks would otherwise tell such a caller about plain values.
func redactEnvContractViolations(v []envcontract.Violation, asked []envContractWantedKey) []envcontract.Violation {
	known := map[string]bool{}
	for _, a := range asked {
		known[a.Key] = true
	}
	out := envcontract.PresenceOnly(v)
	for i := range out {
		if !known[out[i].Key] {
			out[i].Key = ""
		}
	}
	return out
}

// auditEnvContractChange logs key names only, never a value.
func (rt *Router) auditEnvContractChange(r *http.Request, name string, keys []string) {
	detail, _ := json.Marshal(map[string]any{"app": name, "keys": keys})
	a := rt.accessActor(r)
	rt.saveAppExpiryAudit(r.Context(), store.AuditEntry{
		ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityWriteSensitive, Method: http.MethodPut, Path: "/api/v1/apps/" + name + "/env/contract",
		StatusCode: http.StatusOK, RemoteAddr: clientIP(r), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action: "app.env.contract.update", Detail: string(detail),
	})
}

// dropAppEnvContract ends the instance's contract so a same-name app starts empty. Failure is logged only.
func (rt *Router) dropAppEnvContract(ctx context.Context, name string) {
	st, ok := rt.envContractStore()
	if !ok {
		return
	}
	if err := st.DeleteAppEnvContract(ctx, name); err != nil {
		rt.logger.Warn("api: delete app: remove env contract failed", slog.String("error", err.Error()), slog.String("name", name))
	}
}
