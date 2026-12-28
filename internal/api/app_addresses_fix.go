package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"slices"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/appaddr"
	"github.com/glincker/levelrail/internal/store"
)

// Outcomes of one finding in a fix.
const (
	addressFixPlanned = "planned"
	addressFixFixed   = "fixed"
	addressFixRebuild = "rebuild_required"
	// Some frameworks read the variable at start, others build it in.
	addressFixMaybeRebuild = "rebuild_maybe"
	addressFixCheckAgain   = "check_again"
	addressFixRefused      = "refused"
	addressFixFailed       = "failed"

	addressRefusedNeedsRoot = "needs_root"
	addressRefusedTarget    = "target_not_writable"
	addressRefusedNoFix     = "no_fix"
	addressFailedRule       = "rule_failed"
	addressFailedNotApplied = "rule_not_applied"
)

const (
	appAddressCodePlanChanged = "app_address_plan_changed"
	appAddressCodeGone        = "app_address_finding_gone"
	appAddressRuleNote        = "added by the address fix"

	privateNetworkRulePattern = "POST /api/v1/private-networks/rules"
	auditActionAddressRule    = "app.address.rule_add"
	addressPlanHashPurpose    = "app-address-plan-v1"
)

type addressFixStep struct {
	finding appaddr.Finding
	item    apiclient.AppAddressFixItem
}

// addressPlanHash binds a confirmation to what was shown: the old value, the
// env version, the new address and the pair a rule would connect. It is keyed, so nobody
// can test guesses of the old value against it.
func addressPlanHash(key []byte, app string, version int, env map[string]string, steps []addressFixStep) string {
	// ref: 6fb65755fdab
	type row struct {
		ID, Old, Status, Reason string
		New                     *apiclient.AppAddressEndpoint
		Rule                    *apiclient.AppAddressRule
	}
	rows := make([]row, 0, len(steps))
	for _, s := range steps {
		rows = append(rows, row{s.finding.ID, env[s.finding.Key], s.item.Status, s.item.Reason, s.item.Finding.NewAddr, s.item.Finding.Rule})
	}
	body, _ := json.Marshal(struct {
		App     string
		Version int
		Rows    []row
	}{app, version, rows})
	m := hmac.New(sha256.New, key)
	m.Write([]byte(addressPlanHashPurpose + "\x00"))
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}

// planAddressFix decides each finding as a whole: a refused rule keeps the variable.
func (rt *Router) planAddressFix(r *http.Request, findings []appaddr.Finding) ([]addressFixStep, error) {
	caller, err := rt.newRefCaller(r)
	if err != nil {
		return nil, err
	}
	// A rule is instance wide, so a root token limited to a team or project may not add one.
	_, _, scope, err := rt.callerScope(r)
	if err != nil {
		return nil, err
	}
	root := rt.callerHasAbility(r, AbilityRoot) && (scope.teams == nil || scope.teams.instance)
	steps := make([]addressFixStep, 0, len(findings))
	for _, f := range findings {
		step := addressFixStep{finding: f, item: apiclient.AppAddressFixItem{Finding: rt.appAddressResource(r.Context(), f), Status: addressFixPlanned}}
		switch {
		case !step.item.Finding.Fixable:
			step.item.Status, step.item.Reason = addressFixRefused, addressRefusedNoFix
		case f.NeedsRule:
			mayAdd := root
			if root {
				// The route needs only write, so the rule gets the agent limits of the rules route.
				if mayAdd, err = rt.agentMayActOnApps(r, AbilityRoot, privateNetworkRulePattern, f.App, f.Target); err != nil {
					return nil, err
				}
			}
			if !mayAdd {
				step.item.Status, step.item.Reason = addressFixRefused, addressRefusedNeedsRoot
				step.item.Command = "private-networks allow " + f.AppID + " " + f.TargetAppID
				break
			}
			ok, err := rt.refAllowed(r.Context(), caller, AbilityWrite, appRef(f.Target))
			if err != nil {
				return nil, err
			}
			if !ok {
				step.item.Status, step.item.Reason = addressFixRefused, addressRefusedTarget
			}
		}
		steps = append(steps, step)
	}
	return steps, nil
}

// handleFixAppAddresses corrects the addresses an app uses to reach other apps.
// It plans unless dry_run is false, and then applies only the plan the hash names.
func (rt *Router) handleFixAppAddresses(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[apiclient.AppAddressFixRequest](w, r, maxDecodeBodyBytes)
	if !ok {
		return
	}
	app := r.PathValue("name")
	if len(req.IDs) == 0 {
		writeError(w, http.StatusBadRequest, "ids are required")
		return
	}
	dryRun := req.DryRun == nil || *req.DryRun
	if !rt.authorizeRefs(w, r, AbilityWrite, notFoundAs(http.StatusNotFound, "app not found"), appRef(app)) {
		return
	}
	st, ok := rt.apps.(envApplyStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "env apply is not available on this control plane")
		return
	}
	defer lockAppName(app)()
	svc, ok := rt.loadRevealApp(w, r, app)
	if !ok {
		return
	}
	version, err := st.EnvVersion(r.Context(), app)
	if err != nil {
		rt.internalError(w, "api: app address fix: read env version", err, slog.String("name", app))
		return
	}
	_, all, err := rt.appAddressFindings(r, app, "")
	if err != nil {
		rt.internalError(w, "api: app address fix failed", err, slog.String("name", app))
		return
	}
	var chosen []appaddr.Finding
	for _, f := range all {
		if slices.Contains(req.IDs, f.ID) {
			chosen = append(chosen, f)
		}
	}
	if len(chosen) != len(slices.Compact(slices.Sorted(slices.Values(req.IDs)))) {
		writeCodedError(w, http.StatusConflict, appAddressCodeGone, "a finding changed or is already fixed; list the addresses again")
		return
	}
	steps, err := rt.planAddressFix(r, chosen)
	if err != nil {
		rt.internalError(w, "api: app address fix: authorize", err, slog.String("name", app))
		return
	}
	out := apiclient.AppAddressFixResult{App: app, DryRun: dryRun, PlanHash: addressPlanHash(rt.sec.alertKey, app, version, svc.Env, steps)}

	byKey := map[string][]appaddr.Finding{}
	for _, s := range steps {
		if s.item.Status == addressFixPlanned && s.finding.ChangesValue() {
			byKey[s.finding.Key] = append(byKey[s.finding.Key], s.finding)
		}
	}
	set := map[string]string{}
	for key, findings := range byKey {
		value, ok := appaddr.Rewrite(svc.Env[key], findings)
		if !ok {
			writeError(w, http.StatusConflict, "the value of "+key+" cannot be rewritten automatically; edit it by hand")
			return
		}
		set[key] = value
	}
	out.RebuildRequired = len(buildTimeEnvChanges(svc.Env, envWith(svc.Env, set))) > 0
	if !dryRun {
		if req.PlanHash != out.PlanHash {
			writeCodedError(w, http.StatusConflict, appAddressCodePlanChanged, "the plan changed since it was shown; review it again")
			return
		}
		if !rt.applyAddressFix(w, r, st, app, version, set, steps, &out) {
			return
		}
	}
	out.Items = make([]apiclient.AppAddressFixItem, 0, len(steps))
	for _, s := range steps {
		out.Items = append(out.Items, s.item)
	}
	writeJSON(w, http.StatusOK, out)
}

// envWith is env with set applied, leaving env as it was.
func envWith(env, set map[string]string) map[string]string {
	out := make(map[string]string, len(env)+len(set))
	maps.Copy(out, env)
	maps.Copy(out, set)
	return out
}

// applyAddressFix runs every refusal check before it changes anything, adds the
// rules, then writes the variables. A failed write takes the rules back.
func (rt *Router) applyAddressFix(w http.ResponseWriter, r *http.Request, st envApplyStore, app string, version int, set map[string]string, steps []addressFixStep, out *apiclient.AppAddressFixResult) bool {
	if !slices.ContainsFunc(steps, func(s addressFixStep) bool { return s.item.Status == addressFixPlanned }) {
		return true
	}
	if rt.refuseIfProtected(w, r, app) {
		return false
	}
	svc, ok := rt.loadRevealApp(w, r, app)
	if !ok {
		return false
	}
	// A restart does not change a value that was built into the app.
	restarts := func() bool {
		return !svc.Suspended && len(set) > len(buildTimeEnvChanges(svc.Env, envWith(svc.Env, set)))
	}
	contractDone := noEnvContractWarning
	if len(set) > 0 {
		if rt.refuseIfProtectedEnvironment(w, r, app, hintRuntimeChangeProtected) || rt.refuseModelOwned(w, r, app, slices.Sorted(maps.Keys(set))...) {
			return false
		}
		target := *svc
		target.Env = envWith(svc.Env, set)
		if contractDone, ok = rt.envContractWriteGuardService(w, r, svc, &target); !ok {
			return false
		}
		if restarts() && rt.refuseRestart(w, r, app) {
			return false
		}
	}

	rules := rt.addAddressRules(r, app, set, steps)
	rebuild := buildTimeEnvChanges(svc.Env, envWith(svc.Env, set))
	out.RebuildRequired = len(rebuild) > 0
	apply := envApplyRequest{Set: set, ExpectedVersion: &version}
	var res store.EnvApplyResult
	if len(set) > 0 {
		var err error
		if res, err = st.ApplyEnvPlan(r.Context(), app, store.EnvPlan{Set: set, ExpectedVersion: &version}); err != nil {
			rt.dropAddressRules(r, app, slices.Collect(maps.Values(rules)))
			rt.writeEnvApplyError(w, app, apply, err)
			return false
		}
		contractDone()
	}
	rt.auditAddressRules(r, app, rules)
	if res.Changed {
		rt.afterEnvApply(r, app, apply, res)
		if restarts() {
			if !rt.restartAfterWrite(w, r, app, "the address was changed") {
				return false
			}
			out.Restarted = true
		}
	}
	for i := range steps {
		if steps[i].item.Status != addressFixPlanned {
			continue
		}
		switch f := steps[i].finding; {
		case slices.Contains(rebuild, f.Key):
			steps[i].item.Status = addressFixRebuild
		case f.ChangesValue() && appaddr.BrowserKey(f.Key):
			steps[i].item.Status = addressFixMaybeRebuild
		case f.LeavesPort():
			steps[i].item.Status = addressFixCheckAgain
		default:
			steps[i].item.Status = addressFixFixed
		}
	}
	return true
}

// addAddressRules adds the planned rules and returns the id of each pair it kept. A variable is
// written as a whole, so one rule that failed fails every finding of its key and leaves it out of set.
func (rt *Router) addAddressRules(r *http.Request, app string, set map[string]string, steps []addressFixStep) map[[2]string]string {
	rules, failed, failedKeys := map[[2]string]string{}, map[[2]string]string{}, map[string]string{}
	planned := func(s addressFixStep) bool { return s.item.Status == addressFixPlanned && s.finding.NeedsRule }
	for _, s := range steps {
		if !planned(s) {
			continue
		}
		p := [2]string{s.finding.AppID, s.finding.TargetAppID}
		if rules[p] == "" && failed[p] == "" {
			id, enforced, err := rt.addPrivateNetworkRule(r.Context(), rt.privateNetworks, p[0], p[1], appAddressRuleNote)
			if err != nil {
				rt.logger.Error("api: app address fix: add rule failed", slog.String("name", app), slog.String("error", err.Error()))
				failed[p] = addressFailedRule
			} else {
				rules[p] = id
				if !enforced {
					failed[p] = addressFailedNotApplied
				}
			}
		}
		if failed[p] != "" {
			failedKeys[s.finding.Key] = failed[p]
		}
	}
	used := map[[2]string]bool{}
	for i := range steps {
		f := steps[i].finding
		if reason := failedKeys[f.Key]; reason != "" && steps[i].item.Status == addressFixPlanned {
			steps[i].item.Status, steps[i].item.Reason = addressFixFailed, reason
			delete(set, f.Key)
		}
		if planned(steps[i]) {
			used[[2]string{f.AppID, f.TargetAppID}] = true
		}
	}
	var unused []string
	for p, id := range rules {
		if !used[p] {
			unused = append(unused, id)
			delete(rules, p)
		}
	}
	rt.dropAddressRules(r, app, unused)
	return rules
}

// dropAddressRules takes rules back, also when the caller has gone away.
func (rt *Router) dropAddressRules(r *http.Request, app string, ids []string) {
	if len(ids) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), privateNetworkEnforceTimeout)
	defer cancel()
	for _, id := range ids {
		if err := rt.privateNetworks.Store.DeletePrivateNetworkRule(ctx, id); err != nil {
			rt.logger.Error("api: app address fix: remove rule failed", slog.String("name", app), slog.String("rule_id", id), slog.String("error", err.Error()))
		}
	}
	rt.privateNetworks.enforce(ctx, rt)
}

// auditAddressRules writes one row per rule the fix added.
func (rt *Router) auditAddressRules(r *http.Request, app string, rules map[[2]string]string) {
	a := rt.accessActor(r)
	for p, id := range rules {
		detail, err := json.Marshal(map[string]string{"app": app, "from": p[0], "to": p[1], "rule_id": id})
		if err != nil {
			rt.logger.Warn("api: app address fix: encode audit detail failed", slog.String("name", app), slog.String("error", err.Error()))
			continue
		}
		rt.saveAppExpiryAudit(context.WithoutCancel(r.Context()), store.AuditEntry{
			ActorType: a.kind, ActorID: a.id, ActorName: a.name,
			Ability: AbilityRoot, Method: http.MethodPost, Path: r.URL.Path,
			StatusCode: http.StatusOK, RemoteAddr: clientIP(r), ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
			Action: auditActionAddressRule, Detail: string(detail),
		})
	}
}
