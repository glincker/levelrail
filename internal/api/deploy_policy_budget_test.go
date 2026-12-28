package api

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/policy"
)

type budgetRules struct {
	AlertRules
	rules []alerting.Rule
	err   error
}

func (b budgetRules) ListRulesForResource(context.Context, string) ([]alerting.Rule, error) {
	return b.rules, b.err
}

func TestErrorBudgetState(t *testing.T) {
	rt, _ := newTestRouter(t)
	ctx := context.Background()
	now := time.Now()
	on := policy.Set{policy.RuleRequireErrorBudget: {Mode: policy.ModeEnforce}}
	if rt.errorBudgetState(ctx, policy.Set{}, "web", now) != nil {
		t.Fatal("an off rule must not read anything")
	}
	rt.alertRules = budgetRules{}
	if st := rt.errorBudgetState(ctx, on, "web", now); st == nil || st.Unknown != "" || len(st.SLOs) != 0 {
		t.Fatalf("no objective = %+v", st)
	}
	rt.alertRules = budgetRules{err: errors.New("boom")}
	if st := rt.errorBudgetState(ctx, on, "web", now); st.Unknown == "" {
		t.Fatal("unreadable rules must be unknown")
	}
	rt.alertRules = budgetRules{rules: []alerting.Rule{{Name: "slo", Kind: alerting.KindSLOBurn,
		SLO: &alerting.SLOConfig{Objective: alerting.SLOAvailability, Target: 99.9}}}}
	rt.telemetry = nil
	if st := rt.errorBudgetState(ctx, on, "web", now); st.Unknown == "" {
		t.Fatal("an objective without metrics must be unknown")
	}
}
