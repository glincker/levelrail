package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/policy"
	"github.com/glincker/levelrail/internal/store"
)

const policyModeUnknown = policy.Mode("unknown")

// unverifiableRules need a registry read, so the list reports them unknown.
var unverifiableRules = []struct{ rule, code string }{
	{policy.RuleRequireSignature, policy.CodeSignatureRequired},
	{policy.RuleProvenanceCommit, policy.CodeProvenanceMissing},
}

type complianceException struct {
	ID        int64     `json:"id"`
	Reason    string    `json:"reason"`
	CreatedBy string    `json:"created_by"`
	ExpiresAt time.Time `json:"expires_at"`
}

type complianceFinding struct {
	Rule       string               `json:"rule"`
	Code       string               `json:"code"`
	Mode       policy.Mode          `json:"mode"`
	Message    string               `json:"message"`
	NextAction string               `json:"next_action"`
	Fix        *policyFix           `json:"fix,omitempty"`
	Exception  *complianceException `json:"exception,omitempty"`
}

type complianceApp struct {
	App           string              `json:"app"`
	ProjectID     string              `json:"project_id"`
	EnvironmentID string              `json:"environment_id"`
	Findings      []complianceFinding `json:"findings"`
}

// complianceReport counts apps: failing has an open enforced finding, warning
// only open warnings, excepted has at least one waived finding. RulesOn zero
// means nothing was checked.
type complianceReport struct {
	Checked          int             `json:"checked"`
	Failing          int             `json:"failing"`
	Warning          int             `json:"warning"`
	Excepted         int             `json:"excepted"`
	RulesOn          int             `json:"rules_on"`
	ExceptionMaxDays int             `json:"exception_max_days"`
	Apps             []complianceApp `json:"apps"`
}

func ruleOn(r policy.Rule) bool { return r.Mode != "" && r.Mode != policy.ModeOff }

func withException(f complianceFinding, ex []policy.Exception, now time.Time) complianceFinding {
	// ref: 0d7b3c1d98af
	if e, ok := policy.ExceptionFor(f.Rule, ex, now); ok {
		f.Exception = &complianceException{ID: e.ID, Reason: e.Reason, CreatedBy: e.CreatedBy, ExpiresAt: e.ExpiresAt}
	}
	return f
}

// complianceFindings judges one app by the stored rules without any registry read.
func (rt *Router) complianceFindings(r *http.Request, set policy.Set, svc store.DesiredService, ex []policy.Exception, now time.Time) []complianceFinding {
	ctx := r.Context()
	checkable := policy.Merge(set)
	for _, u := range unverifiableRules {
		delete(checkable, u.rule)
	}
	subj := deployPolicySubject(svc)
	subj.Backup = rt.backupState(ctx, checkable, svc)
	subj.Budget = rt.errorBudgetState(ctx, checkable, svc.Name, now)
	subj.Licenses = rt.licenseState(ctx, checkable, svc)
	open, excepted := policy.ApplyExceptions(policy.Evaluate(checkable, subj), ex, now)
	out := []complianceFinding{}
	add := func(v policy.Violation, waived bool) {
		f := complianceFinding{Rule: v.Rule, Code: v.Code, Mode: v.Mode, Message: v.Message, NextAction: v.NextAction}
		if waived {
			f = withException(f, ex, now)
		} else if plan, ok := rt.planPolicyFix(r, svc, set, v.Code, false); ok {
			f.Fix = &plan.fix
		}
		out = append(out, f)
	}
	for _, v := range open {
		add(v, false)
	}
	for _, v := range excepted {
		add(v, true)
	}
	for _, u := range unverifiableRules {
		if ruleOn(set[u.rule]) {
			out = append(out, withException(complianceFinding{Rule: u.rule, Code: u.code, Mode: policyModeUnknown,
				Message: "not checked here because it needs a registry read", NextAction: "The deploy gate checks this rule on the next deploy."}, ex, now))
		}
	}
	return out
}

func (rt *Router) exceptionsByApp(ctx context.Context) map[string][]policy.Exception {
	out := map[string][]policy.Exception{}
	db := rt.policyExceptionDB()
	if db == nil {
		return out
	}
	rows, err := db.ListPolicyExceptions(ctx, "")
	if err != nil {
		rt.logger.Warn("api: compliance: read exceptions failed, rules apply", slog.String("error", err.Error()))
		return out
	}
	for _, e := range rows {
		out[e.App] = append(out[e.App], toPolicyException(e))
	}
	return out
}

func (a *complianceReport) add(app complianceApp) {
	var failing, warning, excepted bool
	for _, f := range app.Findings {
		switch {
		case f.Exception != nil:
			excepted = true
		case f.Mode == policy.ModeEnforce:
			failing = true
		case f.Mode == policy.ModeWarn:
			warning = true
		}
	}
	switch {
	case failing:
		a.Failing++
	case warning:
		a.Warning++
	}
	if excepted {
		a.Excepted++
	}
	if len(app.Findings) > 0 {
		a.Apps = append(a.Apps, app)
	}
}

// storedPolicySets reads every rule set, keyed scope/id.
func storedPolicySets(ctx context.Context, db deployPolicyStore) (map[string]policy.Set, error) {
	stored, err := db.ListDeployPolicies(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]policy.Set{}
	for _, p := range stored {
		out[p.Scope+"/"+p.ScopeID] = p.Rules
	}
	return out, nil
}

func policySetFor(byScope map[string]policy.Set, svc store.DesiredService) policy.Set {
	return policy.Merge(byScope[policy.ScopeOrg+"/"+policy.OrgScopeID], byScope[policy.ScopeProject+"/"+svc.ProjectID], byScope[policy.ScopeEnvironment+"/"+svc.EnvironmentID])
}

// handlePolicyCompliance handles GET /api/v1/deploy-policies/compliance.
func (rt *Router) handlePolicyCompliance(w http.ResponseWriter, r *http.Request) {
	db, ok := rt.deployPolicyOrNotImplemented(w)
	if !ok {
		return
	}
	canRead, _, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: compliance: resolve caller", err)
		return
	}
	svcs, err := rt.apps.ListDesiredServices(r.Context())
	if err != nil {
		rt.internalError(w, "api: compliance: list apps", err)
		return
	}
	byScope, err := storedPolicySets(r.Context(), db)
	if err != nil {
		rt.internalError(w, "api: compliance: list policies", err)
		return
	}
	project := r.URL.Query().Get("project")
	exceptions, now := rt.exceptionsByApp(r.Context()), time.Now()
	res := complianceReport{Apps: []complianceApp{}, ExceptionMaxDays: rt.policyExceptionMaxDays(r.Context())}
	rulesOn := map[string]bool{}
	for _, svc := range svcs {
		if project != "" && svc.ProjectID != project || !canRead(svc.Name) {
			continue
		}
		res.Checked++
		set := policySetFor(byScope, svc)
		for id, rule := range set {
			if ruleOn(rule) {
				rulesOn[id] = true
			}
		}
		res.add(complianceApp{App: svc.Name, ProjectID: svc.ProjectID, EnvironmentID: svc.EnvironmentID,
			Findings: rt.complianceFindings(r, set, svc, exceptions[svc.Name], now)})
	}
	res.RulesOn = len(rulesOn)
	writeJSON(w, http.StatusOK, res)
}

// handlePolicyPresets handles GET /api/v1/deploy-policies/presets.
func (rt *Router) handlePolicyPresets(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"presets": policy.Presets()})
}
