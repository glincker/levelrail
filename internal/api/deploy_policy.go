package api

import (
	"cmp"
	"context"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/store"
)

const (
	policyOverrideForbiddenCode = "policy_override_forbidden"
	policyOverrideReasonCode    = "policy_override_reason_required"
	policySignersRequiredCode   = "policy_signers_required"
	appEventPolicySignature     = "policy.signature"
	appEventPolicyProvenance    = "policy.provenance"
	appEventPolicyOverride      = "policy.override"
)

// deployPolicyStore is the persistence deploy guardrails need; *store.DB
// satisfies it.
type deployPolicyStore interface {
	GetDeployPolicy(ctx context.Context, scope, scopeID string) (policy.Set, error)
	SetDeployPolicy(ctx context.Context, scope, scopeID string, set policy.Set, by string) error
	DeleteDeployPolicy(ctx context.Context, scope, scopeID string) error
	ListDeployPolicies(ctx context.Context) ([]store.DeployPolicy, error)
}

func (rt *Router) deployPolicyDB() deployPolicyStore {
	for _, candidate := range []any{rt.apps, rt.projects, rt.policies} {
		if s, ok := candidate.(deployPolicyStore); ok {
			return s
		}
	}
	return nil
}

// effectivePolicy merges the org, project and environment rule sets, the
// most specific scope winning per rule.
func (rt *Router) effectivePolicy(ctx context.Context, projectID, environmentID string) (policy.Set, error) {
	db := rt.deployPolicyDB()
	if db == nil {
		return nil, nil
	}
	org, err := db.GetDeployPolicy(ctx, policy.ScopeOrg, policy.OrgScopeID)
	if err != nil {
		return nil, err
	}
	layers := []policy.Set{org}
	for _, l := range []struct{ scope, id string }{{policy.ScopeProject, projectID}, {policy.ScopeEnvironment, environmentID}} {
		if l.id == "" {
			continue
		}
		s, err := db.GetDeployPolicy(ctx, l.scope, l.id)
		if err != nil {
			return nil, err
		}
		layers = append(layers, s)
	}
	return policy.Merge(layers...), nil
}

func deployPolicySubject(svc store.DesiredService) policy.Subject {
	subj := policy.Subject{Image: svc.Image, Labels: svc.Labels, Replicas: svc.Replicas}
	if svc.Resources != nil {
		subj.MemoryBytes, subj.NanoCPUs = svc.Resources.MemoryBytes, svc.Resources.NanoCPUs
	}
	if svc.Health != nil {
		subj.HasReadiness = svc.Health.Readiness != nil
	}
	for _, bm := range svc.BindMounts {
		subj.HostMounts = append(subj.HostMounts, bm.HostPath)
	}
	readOnly, egress := effectiveReadOnlyRootfs(svc), ""
	if svc.Egress != nil {
		egress = svc.Egress.Mode
	}
	subj.ReadOnlyRootfs, subj.EgressMode = &readOnly, &egress
	return subj
}

// policyOverride is the audited escape hatch from enforced guardrails.
type policyOverride struct {
	PolicyOverride bool   `json:"override_policy,omitempty"`
	PolicyReason   string `json:"override_policy_reason,omitempty"`
	// PolicyCodes are the violation codes the caller saw and accepts, as service:code when the violation
	// names a service; any other one still blocks.
	PolicyCodes []string `json:"override_policy_codes,omitempty"`
}

type policyViolationBody struct {
	Error      string             `json:"error"`
	Code       string             `json:"code"`
	Violations []policy.Violation `json:"violations"`
}

// violationText is every violation in one message, for clients that show only the error text.
func violationText(vs []policy.Violation) string {
	parts := make([]string, 0, len(vs))
	for _, v := range vs {
		text := v.Message + ". " + v.NextAction
		if v.Service != "" {
			text = v.Service + ": " + text
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, " ")
}

// policyGate refuses a deploy that breaks an enforced rule. An override
// needs the root ability, a reason and the code of every blocking violation,
// and leaves an app event behind. ok false means a response was already written.
func (rt *Router) policyGate(w http.ResponseWriter, r *http.Request, svc store.DesiredService, o policyOverride) (note string, ok bool) {
	blocking, ok := rt.blockingViolations(w, r, svc)
	if !ok {
		return "", false
	}
	return rt.settlePolicy(w, r, svc.Name, blocking, o)
}

// policyGateServices is policyGate for a deploy of several services: every violation is reported at
// once and an override names each as service:code.
func (rt *Router) policyGateServices(w http.ResponseWriter, r *http.Request, services []store.DesiredService, o policyOverride) bool {
	var all []policy.Violation
	for _, svc := range services {
		blocking, ok := rt.blockingViolations(w, r, svc)
		if !ok {
			return false
		}
		for _, v := range blocking {
			v.Service = svc.Name
			all = append(all, v)
		}
	}
	_, ok := rt.settlePolicy(w, r, "", all, o)
	return ok
}

// blockingViolations evaluates svc's effective policy. ok false means a response was already written.
func (rt *Router) blockingViolations(w http.ResponseWriter, r *http.Request, svc store.DesiredService) (blocking []policy.Violation, ok bool) {
	blocking, err := rt.policyBlocking(r.Context(), svc, func(e store.AppEvent) { rt.recordAppEvent(r, e) })
	if err != nil {
		rt.internalError(w, "api: deploy policy: load", err, slog.String("name", svc.Name))
		return nil, false
	}
	return blocking, true
}

// policyBlocking is the one evaluation behind every deploy gate; record gets the verdicts for the app timeline.
func (rt *Router) policyBlocking(ctx context.Context, svc store.DesiredService, record func(store.AppEvent)) ([]policy.Violation, error) {
	set, err := rt.effectivePolicy(ctx, svc.ProjectID, svc.EnvironmentID)
	if err != nil {
		return nil, err
	}
	subj := deployPolicySubject(svc)
	subj.Signature = rt.signatureVerdict(ctx, set, svc.Image)
	if subj.Signature != nil {
		record(store.AppEvent{AppName: svc.Name, Kind: appEventPolicySignature, Title: "Image signature checked", Detail: signatureVerdictNote(subj.Signature)})
	}
	subj.Provenance = rt.provenanceVerdict(ctx, set, svc)
	if subj.Provenance != nil {
		record(store.AppEvent{AppName: svc.Name, Kind: appEventPolicyProvenance, Title: "Image provenance checked", Detail: subj.Provenance.Note()})
	}
	subj.Backup = rt.backupState(ctx, set, svc)
	subj.Budget = rt.errorBudgetState(ctx, set, svc.Name, time.Now())
	if !deploy.ImageUnresolved(ctx) {
		subj.Licenses = rt.licenseState(ctx, set, svc)
	}
	vs, excepted := rt.splitPolicy(ctx, svc.Name, set, subj)
	if waived := policy.Blocking(excepted); len(waived) > 0 {
		record(exceptionEvent(svc.Name, waived))
	}
	for _, v := range vs {
		if !v.Blocks() {
			rt.logger.Warn("api: deploy policy warning", slog.String("name", svc.Name), slog.String("code", v.Code))
		}
	}
	return policy.Blocking(vs), nil
}

// settlePolicy refuses blocking violations or records the override that waives them. app owns the ones
// that name no service.
func (rt *Router) settlePolicy(w http.ResponseWriter, r *http.Request, app string, blocking []policy.Violation, o policyOverride) (note string, ok bool) {
	if len(blocking) == 0 {
		return "", true
	}
	if !o.PolicyOverride {
		writeJSON(w, http.StatusUnprocessableEntity, policyViolationBody{
			Error:      violationText(blocking),
			Code:       policy.CodeViolation,
			Violations: blocking,
		})
		return "", false
	}
	if !rt.callerHasAbility(r, AbilityRoot) {
		writeCodedError(w, http.StatusForbidden, policyOverrideForbiddenCode, "overriding a deploy policy needs the root ability")
		return "", false
	}
	reason := strings.TrimSpace(o.PolicyReason)
	if reason == "" {
		writeCodedError(w, http.StatusBadRequest, policyOverrideReasonCode, "override_policy_reason is required to override a deploy policy")
		return "", false
	}
	codes := map[string][]string{}
	var unaccepted []policy.Violation
	for _, v := range blocking {
		codes[cmp.Or(v.Service, app)] = append(codes[cmp.Or(v.Service, app)], v.Code)
		if !slices.Contains(o.PolicyCodes, v.AcceptCode()) {
			unaccepted = append(unaccepted, v)
		}
	}
	if len(unaccepted) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, policyViolationBody{
			Error:      "The override does not accept every violation (override_policy_codes): " + violationText(unaccepted),
			Code:       policy.CodeViolation,
			Violations: blocking,
		})
		return "", false
	}
	for _, name := range slices.Sorted(maps.Keys(codes)) {
		rt.recordAppEvent(r, store.AppEvent{AppName: name, Kind: appEventPolicyOverride, Title: "Deploy policy overridden", Detail: reason, Keys: codes[name]})
	}
	return "PolicyOverride: " + reason, true
}

// policyAdmit refuses a write that redeploys an image the effective policy
// blocks. It never accepts an override, so a file or a plain PUT cannot
// weaken a guardrail; only the audited deploy endpoint can. ok false means
// a response was written.
func (rt *Router) policyAdmit(w http.ResponseWriter, r *http.Request, svc store.DesiredService) bool {
	_, ok := rt.policyGate(w, r, svc, policyOverride{})
	return ok
}

// iacAppPolicy lets the IaC plan report the same findings a deploy would
// hit, so a violation shows in the diff instead of as a 422 at apply.
func (rt *Router) iacAppPolicy(r *http.Request) iac.AppPolicyFunc {
	return func(in iac.AppPolicyInput) ([]iac.PolicyFinding, error) {
		set, err := rt.effectivePolicy(r.Context(), in.ProjectID, in.EnvironmentID)
		if err != nil || len(set) == 0 {
			return nil, err
		}
		subj := policy.Subject{Image: in.Image, MemoryBytes: in.MemoryBytes, NanoCPUs: in.NanoCPUs,
			HasReadiness: in.HasReadiness, Labels: in.Labels, Replicas: in.Replicas}
		// An app built from its repository has no image to look up yet.
		if in.Image != "" {
			subj.Signature = rt.signatureVerdict(r.Context(), set, in.Image)
		}
		var out []iac.PolicyFinding
		for _, v := range rt.evaluatePolicy(r.Context(), in.Name, set, subj) {
			// A plan has no app to look up rehearsals for; the apply gate judges it.
			blocking := v.Blocks() && v.Rule != policy.RuleRequireRehearsal
			out = append(out, iac.PolicyFinding{Code: v.Code, Message: v.Message, NextAction: v.NextAction, Blocking: blocking})
		}
		if in.Image == "" {
			out = append(out, uncheckedImageRules(set)...)
		}
		return out, nil
	}
}

type deployPolicyResource struct {
	Scope     string     `json:"scope"`
	ScopeID   string     `json:"scope_id"`
	Rules     policy.Set `json:"rules"`
	UpdatedBy string     `json:"updated_by,omitempty"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

func toDeployPolicyResource(p store.DeployPolicy) deployPolicyResource {
	res := deployPolicyResource{Scope: p.Scope, ScopeID: p.ScopeID, Rules: p.Rules, UpdatedBy: p.UpdatedBy}
	if !p.UpdatedAt.IsZero() {
		t := p.UpdatedAt
		res.UpdatedAt = &t
	}
	return res
}

func (rt *Router) deployPolicyOrNotImplemented(w http.ResponseWriter) (deployPolicyStore, bool) {
	db := rt.deployPolicyDB()
	if db == nil {
		writeError(w, http.StatusNotImplemented, "deploy policies are not available on this control plane")
	}
	return db, db != nil
}

func validPolicyScope(scope string) bool {
	return scope == policy.ScopeOrg || scope == policy.ScopeProject || scope == policy.ScopeEnvironment
}

// handleListDeployPolicies handles GET /api/v1/deploy-policies.
func (rt *Router) handleListDeployPolicies(w http.ResponseWriter, r *http.Request) {
	db, ok := rt.deployPolicyOrNotImplemented(w)
	if !ok {
		return
	}
	list, err := db.ListDeployPolicies(r.Context())
	if err != nil {
		rt.internalError(w, "api: deploy policy: list", err)
		return
	}
	out := make([]deployPolicyResource, 0, len(list))
	for _, p := range list {
		out = append(out, toDeployPolicyResource(p))
	}
	writeJSON(w, http.StatusOK, out)
}

type deployPolicyBody struct {
	Rules policy.Set `json:"rules"`
}

// handleSetDeployPolicy handles PUT /api/v1/deploy-policies/{scope}/{id}.
// The org scope uses the id "org".
func (rt *Router) handleSetDeployPolicy(w http.ResponseWriter, r *http.Request) {
	db, ok := rt.deployPolicyOrNotImplemented(w)
	if !ok {
		return
	}
	scope, id := r.PathValue("scope"), r.PathValue("id")
	if !validPolicyScope(scope) || (scope == policy.ScopeOrg && id != policy.OrgScopeID) {
		writeError(w, http.StatusBadRequest, "scope must be org (id org), project or environment")
		return
	}
	var body deployPolicyBody
	if err := decodeJSONBody(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if body.Rules == nil {
		body.Rules = policy.Set{}
	}
	if err := policy.Validate(body.Rules); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if signatureRuleOn(body.Rules) {
		rt.signerMu.Lock()
		defer rt.signerMu.Unlock()
		// Without a signer every deploy would be refused, so turning the rule on is refused first.
		if n, known := rt.trustedSignerCount(r.Context()); known && n == 0 {
			writeCodedError(w, http.StatusUnprocessableEntity, policySignersRequiredCode, "add a trusted signer before requiring signed images")
			return
		}
	}
	if err := db.SetDeployPolicy(r.Context(), scope, id, body.Rules, rt.eventActor(r)); err != nil {
		rt.internalError(w, "api: deploy policy: save", err)
		return
	}
	writeJSON(w, http.StatusOK, deployPolicyResource{Scope: scope, ScopeID: id, Rules: body.Rules})
}

// handleDeleteDeployPolicy handles DELETE /api/v1/deploy-policies/{scope}/{id}.
func (rt *Router) handleDeleteDeployPolicy(w http.ResponseWriter, r *http.Request) {
	db, ok := rt.deployPolicyOrNotImplemented(w)
	if !ok {
		return
	}
	scope, id := r.PathValue("scope"), r.PathValue("id")
	if !validPolicyScope(scope) {
		writeError(w, http.StatusBadRequest, "scope must be org, project or environment")
		return
	}
	if err := db.DeleteDeployPolicy(r.Context(), scope, id); err != nil {
		rt.internalError(w, "api: deploy policy: delete", err)
		return
	}
	writeJSON(w, http.StatusOK, deployPolicyResource{Scope: scope, ScopeID: id, Rules: policy.Set{}})
}

type policyCheckBody struct {
	// App limits the check to one app; empty checks every app.
	App string `json:"app,omitempty"`
	// Scope, ScopeID and Rules preview an unsaved rule set in place of the
	// stored one for that scope.
	Scope   string     `json:"scope,omitempty"`
	ScopeID string     `json:"scope_id,omitempty"`
	Rules   policy.Set `json:"rules,omitempty"`
	// HistoryDays also judges the successful deploys of that many past days.
	HistoryDays int `json:"history_days,omitempty"`
}

type policyCheckApp struct {
	App         string             `json:"app"`
	ProjectID   string             `json:"project_id,omitempty"`
	Environment string             `json:"environment_id,omitempty"`
	Violations  []policy.Violation `json:"violations"`
	WouldFail   bool               `json:"would_fail"`
}

type policyCheckResult struct {
	Checked int              `json:"checked"`
	Failing int              `json:"failing"`
	Warning int              `json:"warning"`
	Apps    []policyCheckApp `json:"apps"`
	History *policyHistory   `json:"history,omitempty"`
}

// handleCheckDeployPolicy handles POST /api/v1/deploy-policies/check: a
// dry run of what would fail against current apps. It never changes anything.
func (rt *Router) handleCheckDeployPolicy(w http.ResponseWriter, r *http.Request) {
	db, ok := rt.deployPolicyOrNotImplemented(w)
	if !ok {
		return
	}
	var body policyCheckBody
	if r.ContentLength != 0 {
		if err := decodeJSONBody(r, &body); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	if body.Rules != nil {
		if !validPolicyScope(body.Scope) || body.ScopeID == "" {
			writeError(w, http.StatusBadRequest, "scope and scope_id are required with rules")
			return
		}
		if err := policy.Validate(body.Rules); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	refs := []resourceRef{}
	if body.App != "" {
		refs = append(refs, appRef(body.App))
	}
	if body.Rules != nil && body.Scope == policy.ScopeEnvironment {
		refs = append(refs, environmentRef(body.ScopeID))
	}
	if len(refs) > 0 && !rt.authorizeRefs(w, r, AbilityRead, notFoundAs(http.StatusNotFound, "not found"), refs...) {
		return
	}
	canRead, _, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: deploy policy: resolve caller", err)
		return
	}
	svcs, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		rt.internalError(w, "api: deploy policy: list apps", err)
		return
	}
	stored, err := db.ListDeployPolicies(r.Context())
	if err != nil {
		rt.internalError(w, "api: deploy policy: list", err)
		return
	}
	byScope := map[string]policy.Set{}
	for _, p := range stored {
		byScope[p.Scope+"/"+p.ScopeID] = p.Rules
	}
	if body.Rules != nil {
		byScope[body.Scope+"/"+body.ScopeID] = body.Rules
	}
	res := policyCheckResult{Apps: []policyCheckApp{}}
	past := map[string]policy.Set{}
	for _, svc := range svcs {
		if body.App != "" && svc.Name != body.App || !canRead(svc.Name) {
			continue
		}
		res.Checked++
		set := policy.Merge(byScope[policy.ScopeOrg+"/"+policy.OrgScopeID], byScope[policy.ScopeProject+"/"+svc.ProjectID], byScope[policy.ScopeEnvironment+"/"+svc.EnvironmentID])
		if image := imageRulesOn(set); body.HistoryDays > 0 && len(image) > 0 {
			past[svc.Name] = image
		}
		subj := deployPolicySubject(svc)
		subj.Backup = rt.backupState(r.Context(), set, svc)
		subj.Budget = rt.errorBudgetState(r.Context(), set, svc.Name, time.Now())
		subj.Licenses = rt.licenseState(r.Context(), set, svc)
		vs := rt.evaluatePolicy(r.Context(), svc.Name, set, subj)
		if len(vs) == 0 {
			continue
		}
		blocked := len(policy.Blocking(vs)) > 0
		if blocked {
			res.Failing++
		} else {
			res.Warning++
		}
		res.Apps = append(res.Apps, policyCheckApp{App: svc.Name, ProjectID: svc.ProjectID, Environment: svc.EnvironmentID, Violations: vs, WouldFail: blocked})
	}
	if res.History, err = rt.policyHistoryFor(r.Context(), past, body.HistoryDays, time.Now()); err != nil {
		rt.internalError(w, "api: deploy policy: deploy history", err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
